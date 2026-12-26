// Package web serves the pages a browser sees: the setup page that shows
// once, the admin pages, the invite page a phone opens, and, later, the
// guest view. html/template over tokens.css and one hand-written sheet; no
// inline styles, no script yet.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w4jnl/doma/internal/auth"
	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/http/middleware"
	"github.com/w4jnl/doma/internal/ratelimit"
	"github.com/w4jnl/doma/internal/service"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// LoginsPerMinute is the per-address limit on admin sign-in attempts.
const LoginsPerMinute = 5

// Web serves the pages.
type Web struct {
	svc      *service.Service
	log      *slog.Logger
	sessions *auth.Sessions
	logins   *ratelimit.Limiter
	// guestWrites holds a guest link to a write a second, thirty in a burst.
	guestWrites *ratelimit.Limiter
	pages       map[string]*template.Template
	now         func() time.Time
	secure      bool
	facts       *ServerFacts
	// challenges are admin sign-ins that passed the password and wait for
	// the code, keyed by a one-time cookie.
	challenges map[string]time.Time
	chMu       sync.Mutex
	// InviteDays is shown on the invite panel.
	InviteDays int
	// proxy, when set, signs the admin in instead of the password form
	// (admin.auth = proxy).
	proxy *auth.Proxy
	// members are the web client's sessions; ceremonies the passkey
	// registrations and sign-ins between their two halves.
	members    *auth.Sessions
	ceremonies map[string]ceremony
	cerMu      sync.Mutex
}

// New parses the templates. secure marks the admin cookie Secure.
func New(svc *service.Service, log *slog.Logger, secure bool) (*Web, error) {
	pages := map[string]*template.Template{}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	mark, err := inlineMark()
	if err != nil {
		return nil, err
	}
	sprite, err := inlineSprite()
	if err != nil {
		return nil, err
	}
	assets, err := assetVersions()
	if err != nil {
		return nil, err
	}
	w := &Web{}
	// every page once per language: a template's functions are fixed when it is parsed
	for _, lang := range langs {
		funcs := template.FuncMap{
			"mark":   func() template.HTML { return mark },
			"sprite": func() template.HTML { return sprite },
			"ago":    func(ms int64) string { return agoIn(lang, ms, w.now()) },
			"date":   func(ms int64) string { return dateIn(lang, ms) },
			// t is a phrase in the page's language, with what it names filled in; lang is
			// that language's code and month a "2006-01" spelled out in it
			"t":    func(phrase string, args ...any) string { return translate(lang, phrase, args...) },
			"lang": func() string { return lang },
			// asset is a static file's address with its content's hash, so a new
			// build's sheet and script are fetched and never an hour-old copy
			"asset": func(name string) string { return "/static/" + name + "?v=" + assets[name] },
			"month": func(m string) string { return monthIn(lang, m) },
			"qty": func(q *float64) string {
				if q == nil {
					return ""
				}
				return strconv.FormatFloat(*q, 'f', -1, 64)
			},
			// colour is a list colour's name in words, for the choice a screen reader says
			"colour": func(token string) string {
				if name, ok := colourNames[token]; ok {
					return name
				}
				return token
			},
			// dict passes more than one value into a defined template
			"dict": func(kv ...any) map[string]any {
				m := map[string]any{}
				for i := 0; i+1 < len(kv); i += 2 {
					if k, ok := kv[i].(string); ok {
						m[k] = kv[i+1]
					}
				}
				return m
			},
		}
		for _, name := range names {
			base := strings.TrimPrefix(name, "templates/")
			if base == "layout.html" || strings.HasPrefix(base, "_") {
				continue
			}
			files := []string{"templates/layout.html", "templates/_side.html", "templates/_arm.html", name}
			if strings.HasPrefix(base, "guest") || base == "_guest_fragment.html" {
				files = append(files, "templates/_guest_list.html", "templates/_guest_panel.html")
			}
			if base == "app_list.html" {
				files = append(files, "templates/_app_rows.html", "templates/_app_panel.html")
			}
			t, err := template.New("layout.html").Funcs(funcs).ParseFS(templateFS, files...)
			if err != nil {
				return nil, fmt.Errorf("template %s: %w", name, err)
			}
			pages[lang+"/"+strings.TrimSuffix(base, ".html")] = t
		}
		// the polled fragment: the list alone, no layout; and the panel, the form with the list,
		// which an add swaps in whole so the field comes back empty without a line of script
		frag, err := template.New("_guest_fragment.html").Funcs(funcs).ParseFS(templateFS, "templates/_guest_fragment.html", "templates/_guest_list.html")
		if err != nil {
			return nil, fmt.Errorf("guest fragment: %w", err)
		}
		pages[lang+"/"+"_guest_fragment"] = frag
		panel, err := template.New("_guest_panel_fragment.html").Funcs(funcs).ParseFS(templateFS, "templates/_guest_panel_fragment.html", "templates/_guest_panel.html", "templates/_guest_list.html")
		if err != nil {
			return nil, fmt.Errorf("guest panel: %w", err)
		}
		pages[lang+"/"+"_guest_panel"] = panel
		// the web client's polled rows and its panel after an add
		rows, err := template.New("_app_rows_fragment.html").Funcs(funcs).ParseFS(templateFS, "templates/_app_rows_fragment.html", "templates/_app_rows.html", "templates/_side.html")
		if err != nil {
			return nil, fmt.Errorf("app rows: %w", err)
		}
		pages[lang+"/"+"_app_rows"] = rows
		apanel, err := template.New("_app_panel_fragment.html").Funcs(funcs).ParseFS(templateFS, "templates/_app_panel_fragment.html", "templates/_app_panel.html", "templates/_app_rows.html", "templates/_side.html")
		if err != nil {
			return nil, fmt.Errorf("app panel: %w", err)
		}
		pages[lang+"/"+"_app_panel"] = apanel
		// the matches under the add field and a row as a field: each a file of its own
		for _, name := range []string{"_app_suggest", "_app_edit"} {
			t, err := template.New(name+".html").Funcs(funcs).ParseFS(templateFS, "templates/"+name+".html")
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			pages[lang+"/"+name] = t
		}
	}
	*w = Web{svc: svc, log: log, sessions: auth.NewSessions(secure), logins: ratelimit.New(LoginsPerMinute, LoginsPerMinute), guestWrites: ratelimit.New(60, 30), pages: pages, now: func() time.Time { return time.Now().UTC() }, secure: secure, challenges: map[string]time.Time{}, InviteDays: 7, members: auth.NewMemberSessions(secure), ceremonies: map[string]ceremony{}}
	return w, nil
}

// SetProxyAuth hands the admin's sign-in to the proxy in front: every
// admin request must carry the identity p vouches for, and the password
// form is not served.
func (h *Web) SetProxyAuth(p *auth.Proxy) { h.proxy = p }

// SetClock replaces the clock, for tests.
func (h *Web) SetClock(now func() time.Time) {
	h.now = now
	h.sessions.Now = now
	h.members.Now = now
}

// Mount registers every page.
func (h *Web) Mount(mux *http.ServeMux) {
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServer(http.FS(static)))))
	mux.HandleFunc("GET /{$}", h.root)
	mux.HandleFunc("GET /setup", h.setupForm)
	mux.HandleFunc("POST /setup", capped(h.setup))
	mux.HandleFunc("GET /admin/login", h.loginForm)
	if h.proxy == nil {
		mux.HandleFunc("POST /admin/login", capped(h.login))
		mux.HandleFunc("GET /admin/login/code", h.codeForm)
		mux.HandleFunc("POST /admin/login/code", capped(h.code))
	}
	mux.HandleFunc("POST /admin/logout", h.admin(h.logout))
	mux.HandleFunc("GET /admin", h.admin(h.households))
	mux.HandleFunc("POST /admin/households", h.admin(h.createHousehold))
	mux.HandleFunc("GET /admin/h/{id}", h.admin(h.household))
	mux.HandleFunc("POST /admin/h/{id}/invite", h.admin(h.ownerInvite))
	mux.HandleFunc("POST /admin/h/{id}/quotas", h.admin(h.setQuotas))
	mux.HandleFunc("POST /admin/h/{id}/delete", h.admin(h.deleteHousehold))
	mux.HandleFunc("POST /admin/h/{id}/devices/{credential}/revoke", h.admin(h.adminRevokeDevice))
	mux.HandleFunc("GET /admin/h/{id}/export", h.admin(h.exportHousehold))
	mux.HandleFunc("GET /admin/server", h.admin(h.serverPage))
	mux.HandleFunc("POST /admin/server/apns", h.admin(h.uploadAPNSKey))
	mux.HandleFunc("POST /admin/server/backup", h.admin(h.backupNow))
	mux.HandleFunc("POST /admin/server/snapshot", h.admin(h.runSnapshots))
	mux.HandleFunc("POST /admin/server/log", h.admin(h.setLogLevel))
	mux.HandleFunc("POST /admin/server/totp/setup", h.admin(h.totpSetupPage))
	mux.HandleFunc("POST /admin/server/totp/confirm", h.admin(h.totpConfirm))
	mux.HandleFunc("POST /admin/server/totp/off", h.admin(h.totpOff))
	mux.HandleFunc("GET /i/{token}", h.invitePage)
	mux.HandleFunc("GET /g/{token}", h.guest(h.guestPage))
	mux.HandleFunc("GET /g/{token}/list", h.guest(h.guestList))
	mux.HandleFunc("POST /g/{token}/add", h.guest(h.guestAdd))
	mux.HandleFunc("POST /g/{token}/check/{entry}", h.guest(h.guestCheck))
	mux.HandleFunc("POST /g/{token}/clear", h.guest(h.guestClear))
	h.mountApp(mux)
}

// inlineMark is the brand mark from assets/brand, inlined so it takes the
// page's colour; the file is ours and has no user text.
func inlineMark() (template.HTML, error) {
	raw, err := staticFS.ReadFile("static/doma-mark.svg")
	if err != nil {
		return "", err
	}
	svg := string(raw)
	svg = strings.Replace(svg, "<svg ", `<svg class="dm-mark" aria-hidden="true" `, 1)
	if i := strings.Index(svg, "<title>"); i >= 0 {
		if j := strings.Index(svg, "</title>"); j > i {
			svg = svg[:i] + svg[j+len("</title>"):]
		}
	}
	return template.HTML(svg), nil //nolint:gosec // G203: our own asset
}

// colourNames are the six list colours as the design system names them.
var colourNames = map[string]string{"list-1": "teal", "list-2": "sky", "list-3": "violet", "list-4": "plum", "list-5": "gold", "list-6": "moss"}

// inlineSprite is the pictogram sprite from assets/icons, inlined once so
// <use href="#i-name"> works on every page.
func inlineSprite() (template.HTML, error) {
	raw, err := staticFS.ReadFile("static/doma-icons.svg")
	if err != nil {
		return "", err
	}
	svg := string(raw)
	if i := strings.Index(svg, "<svg"); i > 0 {
		svg = svg[i:]
	}
	// the file hides itself with a style attribute, which the pages' CSP refuses: the
	// sheet's .dm-sprite does it here
	svg = strings.Replace(svg, ` style="display:none"`, "", 1)
	svg = strings.Replace(svg, "<svg ", `<svg class="dm-sprite" aria-hidden="true" width="0" height="0" `, 1)
	return template.HTML(svg), nil //nolint:gosec // G203: our own asset
}

// cacheStatic lets a browser keep a static file: for good when the address
// carries the content's hash, as the pages' own links do, since a changed
// file has another address; for an hour otherwise.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		next.ServeHTTP(w, r)
	})
}

// assetVersions is each static file's name with the first bytes of its
// content's hash, which the pages put in its address.
func assetVersions() (map[string]string, error) {
	out := map[string]string{}
	entries, err := staticFS.ReadDir("static")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := staticFS.ReadFile("static/" + e.Name())
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		out[e.Name()] = hex.EncodeToString(sum[:6])
	}
	return out, nil
}

// page is what every template gets.
type page struct {
	Title string
	// Bare pages (setup, login, invite) are one card on ground; Guest pages
	// have the mark and nothing else; the rest have the admin top bar.
	Bare  bool
	Guest bool
	// Live pages load htmx; Alert pages carry the alert favicon.
	Live  bool
	Alert bool
	Nav   string
	CSRF  string
	Error string
	Data  any
	// ProxyAuth and LogoutURL tell the layout who signs the admin in and
	// where Sign out goes; renderBytes fills them.
	ProxyAuth bool
	LogoutURL string
	// Member pages are the web client's: its top bar, the household switcher
	// when there is more than one, and Sign out; Passkeys loads the script.
	Member     bool
	Households []service.WebHousehold
	Household  string
	Passkeys   bool
	// Lists are the household's lists and the person's own, for the sidebar;
	// Current is the list in front, when a list is.
	Lists   []service.WebList
	Current string
	// Lang is the language the page is written in: "en", "nl" or "sk", English
	// when empty. The family's pages take the browser's; the admin's are English.
	Lang string
	// Zone is the household's time zone, in which a member's page writes days.
	Zone *time.Location
	// Hears is set on a member's page that reads itself again when the household
	// changes (a home, a trip, the family, the history); Path is where it asks.
	// A list hears through its own rows instead.
	Hears bool
	Path  string
	// Posted is the form the request carried, so a page that comes back with a
	// refusal still holds what was typed and chosen.
	Posted url.Values
}

// Day is a moment as a day in the household's time zone: 2 Jan 2006, the
// month in the page's language. A trip planned on a phone is that phone's
// midnight, which in UTC is the evening before.
func (p page) Day(ms int64) string {
	lang := p.Lang
	if lang == "" {
		lang = "en"
	}
	return dayIn(lang, ms, p.Zone)
}

func (h *Web) renderBytes(name string, p page) ([]byte, error) {
	lang := p.Lang
	if lang == "" {
		lang = "en"
	}
	t, ok := h.pages[lang+"/"+name]
	if !ok {
		return nil, fmt.Errorf("no template %s", name)
	}
	if h.proxy != nil {
		p.ProxyAuth, p.LogoutURL = true, h.proxy.LogoutURL
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, p); err != nil {
		return nil, fmt.Errorf("render %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

func (h *Web) render(w http.ResponseWriter, status int, name string, p page) {
	body, err := h.renderBytes(name, p)
	if err != nil {
		h.log.Error("render", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// root is the one front door: the family's doma, which signs a browser in
// when it has to and links to the admin pages. Only a server nobody has set
// up yet goes to setup first; under proxy sign-in there is nothing to set up.
func (h *Web) root(w http.ResponseWriter, r *http.Request) {
	if h.proxy == nil {
		ok, err := h.svc.AdminExists(r.Context())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !ok {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
	}
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

func (h *Web) fail(w http.ResponseWriter, r *http.Request, err error) {
	h.log.Error("web error", "err", err, "path", middleware.LogPath(r.URL.Path), "req_id", middleware.GetRequestID(r.Context()))
	if strings.HasPrefix(r.URL.Path, "/app") || strings.HasPrefix(r.URL.Path, "/g/") {
		h.trouble(w, r, http.StatusInternalServerError, "Something went wrong here. Try again in a moment.")
		return
	}
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

// trouble is the page a family member gets when a request cannot be
// answered: the mark, one sentence in their language and the way back.
func (h *Web) trouble(w http.ResponseWriter, r *http.Request, status int, sentence string) {
	h.render(w, status, "app_problem", page{Lang: h.lang(r), Title: "doma", Bare: true, Data: sentence})
}

// setup

type setupData struct{ Login string }

func (h *Web) setupForm(w http.ResponseWriter, r *http.Request) {
	if h.proxy != nil {
		http.NotFound(w, r)
		return
	}
	ok, err := h.svc.AdminExists(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if ok {
		http.NotFound(w, r)
		return
	}
	h.render(w, http.StatusOK, "setup", page{Title: "Set up", Bare: true, Data: setupData{}})
}

func (h *Web) setup(w http.ResponseWriter, r *http.Request) {
	if h.proxy != nil {
		http.NotFound(w, r)
		return
	}
	ok, err := h.svc.AdminExists(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if ok {
		http.NotFound(w, r)
		return
	}
	login := r.PostFormValue("login")
	password := r.PostFormValue("password")
	if password != r.PostFormValue("confirm") {
		h.render(w, http.StatusUnprocessableEntity, "setup", page{Title: "Set up", Bare: true, Error: "The two passwords differ. Type them again.", Data: setupData{Login: login}})
		return
	}
	if err := h.svc.Setup(r.Context(), login, password); err != nil {
		var ve domain.ErrValidation
		if errors.As(err, &ve) {
			h.render(w, http.StatusUnprocessableEntity, "setup", page{Title: "Set up", Bare: true, Error: ve.Msg, Data: setupData{Login: login}})
			return
		}
		if errors.Is(err, domain.ErrConflict) {
			http.NotFound(w, r)
			return
		}
		h.fail(w, r, err)
		return
	}
	if _, err := h.sessions.Start(w); err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

// login

type loginData struct{ Login, Next string }

func safeNext(next string) string {
	if strings.HasPrefix(next, "/admin") && !strings.HasPrefix(next, "//") {
		return next
	}
	return "/admin"
}

func (h *Web) loginForm(w http.ResponseWriter, r *http.Request) {
	if h.proxy != nil {
		if h.proxySession(w, r) == nil {
			h.refused(w)
			return
		}
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther) //nolint:gosec // G710: safeNext allows /admin paths only
		return
	}
	if h.sessions.From(r) != nil {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	h.render(w, http.StatusOK, "login", page{Title: "Sign in", Bare: true, Data: loginData{Next: safeNext(r.URL.Query().Get("next"))}})
}

func (h *Web) login(w http.ResponseWriter, r *http.Request) {
	login := r.PostFormValue("login")
	next := safeNext(r.PostFormValue("next"))
	if ok, _ := h.logins.Allow(middleware.ClientIP(r)); !ok {
		h.render(w, http.StatusTooManyRequests, "login", page{Title: "Sign in", Bare: true, Error: "Too many tries. Wait a minute.", Data: loginData{Login: login, Next: next}})
		return
	}
	if err := h.svc.VerifyAdmin(r.Context(), login, r.PostFormValue("password")); err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			h.log.Info("admin login failed", "ip", middleware.ClientIP(r))
			h.render(w, http.StatusUnauthorized, "login", page{Title: "Sign in", Bare: true, Error: "That name and password do not match.", Data: loginData{Login: login, Next: next}})
			return
		}
		h.fail(w, r, err)
		return
	}
	if on, err := h.svc.TOTPEnabled(r.Context()); err == nil && on {
		id, err := auth.NewToken()
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.chMu.Lock()
		h.challenges[id] = h.now().Add(5 * time.Minute)
		h.chMu.Unlock()
		http.SetCookie(w, &http.Cookie{Name: challengeCookie, Value: id, Path: "/admin/login", HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode, MaxAge: 300}) //nolint:gosec // G124: as the session cookie
		http.Redirect(w, r, "/admin/login/code?next="+next, http.StatusSeeOther)
		return
	}
	if _, err := h.sessions.Start(w); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("admin login", "ip", middleware.ClientIP(r))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

const challengeCookie = "doma_admin_code"

// challenge returns whether the browser passed the password in the last
// five minutes.
func (h *Web) challenge(r *http.Request) (string, bool) {
	c, err := r.Cookie(challengeCookie)
	if err != nil || c.Value == "" {
		return "", false
	}
	h.chMu.Lock()
	defer h.chMu.Unlock()
	exp, ok := h.challenges[c.Value]
	if !ok || exp.Before(h.now()) {
		delete(h.challenges, c.Value)
		return "", false
	}
	return c.Value, true
}

func (h *Web) codeForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.challenge(r); !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	h.render(w, http.StatusOK, "login_code", page{Title: "Sign in", Bare: true, Data: loginData{Next: safeNext(r.URL.Query().Get("next"))}})
}

func (h *Web) code(w http.ResponseWriter, r *http.Request) {
	id, ok := h.challenge(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	next := safeNext(r.PostFormValue("next"))
	if ok, _ := h.logins.Allow(middleware.ClientIP(r)); !ok {
		h.render(w, http.StatusTooManyRequests, "login_code", page{Title: "Sign in", Bare: true, Error: "Too many tries. Wait a minute.", Data: loginData{Next: next}})
		return
	}
	if err := h.svc.VerifyTOTP(r.Context(), r.PostFormValue("code")); err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			h.render(w, http.StatusUnauthorized, "login_code", page{Title: "Sign in", Bare: true, Error: "That code does not match.", Data: loginData{Next: next}})
			return
		}
		h.fail(w, r, err)
		return
	}
	h.chMu.Lock()
	delete(h.challenges, id)
	h.chMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: challengeCookie, Value: "", Path: "/admin/login", MaxAge: -1, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode}) //nolint:gosec // G124: Secure follows server.base_url's scheme
	if _, err := h.sessions.Start(w); err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (h *Web) logout(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	h.sessions.End(w, r)
	if h.proxy != nil && h.proxy.LogoutURL != "" {
		http.Redirect(w, r, h.proxy.LogoutURL, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

// proxySession is the session of a request the proxy vouches for, started
// when there is none or the last one was another user's; nil, with the
// reason logged, when the proxy does not vouch. The session carries the
// CSRF token only: the proxy's word is asked on every request.
func (h *Web) proxySession(w http.ResponseWriter, r *http.Request) *auth.Session {
	user, why := h.proxy.Identify(r)
	if user == "" {
		h.log.Info("proxy sign-in refused", "reason", why, "path", middleware.LogPath(r.URL.Path))
		return nil
	}
	if sess := h.sessions.From(r); sess != nil && sess.User == user {
		return sess
	}
	sess, err := h.sessions.StartUser(w, user)
	if err != nil {
		h.log.Error("proxy sign-in", "err", err)
		return nil
	}
	h.log.Info("admin signed in by the proxy", "user", user, "ip", middleware.ClientIP(r))
	return sess
}

// refused is the page for a request the proxy did not sign in.
func (h *Web) refused(w http.ResponseWriter) {
	h.render(w, http.StatusForbidden, "refused", page{Title: "Sign in", Bare: true})
}

// What a posted form may weigh: a family's page sends a line of text, the
// admin's server page a key file.
const (
	formBytes      = 64 << 10
	adminFormBytes = 1 << 20
)

// capBody bounds a request's body before anything parses it.
func capBody(w http.ResponseWriter, r *http.Request, n int64) {
	r.Body = http.MaxBytesReader(w, r.Body, n)
}

// capped is a form anyone may post, held to a form's size.
func capped(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		capBody(w, r, formBytes)
		fn(w, r)
	}
}

// admin wraps a page that needs the admin's session; a POST also needs the
// CSRF token.
func (h *Web) admin(fn func(http.ResponseWriter, *http.Request, *auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var sess *auth.Session
		if h.proxy != nil {
			if sess = h.proxySession(w, r); sess == nil {
				h.refused(w)
				return
			}
		} else {
			sess = h.sessions.From(r)
		}
		if sess == nil {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/admin/login?next="+r.URL.Path, http.StatusSeeOther) //nolint:gosec // G710: our own login page; next is checked by safeNext on the way back
				return
			}
			http.Error(w, "sign in first", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			capBody(w, r, adminFormBytes)
		}
		if r.Method != http.MethodGet && !auth.CheckCSRF(r, sess) {
			http.Error(w, "the form is stale; reload the page", http.StatusForbidden)
			return
		}
		fn(w, r, sess)
	}
}

// host is base_url's host, with its port when it has one: what an app link
// carries so the app knows which doma it is for.
func (h *Web) host() string {
	if u, err := url.Parse(h.svc.BaseURL()); err == nil {
		return u.Host
	}
	return ""
}

// invitePage is what a phone shows when the link opens in a browser.

type inviteData struct {
	Household, Role, Until string
	// AppLink is doma://invite/<host>#<token>, the host being base_url's so a
	// phone that knows no doma yet learns where to join; html/template would
	// otherwise refuse the scheme. The token is base64url and ours, and rides
	// in the fragment, which never reaches a log.
	AppLink template.URL
	// Person is set when the invite adds a device to that person.
	Person string
}

func (h *Web) invitePage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	inv, err := h.svc.InviteByToken(r.Context(), token)
	if err != nil {
		reason := "Ask the family for a new invite."
		if errors.Is(err, domain.ErrConflict) {
			reason = "That invite was used already. Ask for a new one."
		} else if !errors.Is(err, domain.ErrNotFound) {
			h.fail(w, r, err)
			return
		}
		h.render(w, http.StatusNotFound, "gone", page{Lang: h.lang(r), Title: "Invite", Bare: true, Data: map[string]string{"Reason": reason}})
		return
	}
	// the token travels in the fragment, which never reaches a log
	h.render(w, http.StatusOK, "invite", page{Lang: h.lang(r), Title: "Invite", Bare: true, Data: inviteData{
		Household: inv.Household.Name, Role: string(inv.Role), AppLink: template.URL("doma://invite/" + h.host() + "#" + token), //nolint:gosec // G203: see inviteData
		Until: dateIn(h.lang(r), inv.ExpiresAt), Person: inv.ForPerson,
	}})
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
