package web

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/w4jnl/doma/internal/auth"
	"github.com/w4jnl/doma/internal/domain"
)

// The web client under /app: a family member's browser. It signs in with a
// passkey, or the first time by showing a code the member's phone scans, and
// then reads and writes the household's lists through the same service the
// apps use. No offline support; the apps keep the sync path.

const (
	// householdCookie remembers the household a browser had in front.
	householdCookie = "doma_household"
	// ceremonyCookie binds a passkey ceremony's two halves to one browser.
	ceremonyCookie = "doma_ceremony"
	ceremonyTTL    = 5 * time.Minute
)

func (h *Web) mountApp(mux *http.ServeMux) {
	mux.HandleFunc("GET /app", h.appRoot)
	mux.HandleFunc("GET /app/{$}", h.appRoot)
	mux.HandleFunc("GET /app/wait/{token}", h.appWait)
	mux.HandleFunc("GET /app/v/{token}", h.appVouchPage)
	mux.HandleFunc("POST /app/signout", h.member(h.appSignOut))
	mux.HandleFunc("GET /app/passkey/login/begin", h.passkeyLoginBegin)
	mux.HandleFunc("POST /app/passkey/login/finish", capped(h.passkeyLoginFinish))
	mux.HandleFunc("GET /app/passkey/register/begin", h.member(h.passkeyRegisterBegin))
	mux.HandleFunc("POST /app/passkey/register/finish", h.member(h.passkeyRegisterFinish))
	mux.HandleFunc("GET /app/h/{household}/lists", h.inHousehold(h.appLists))
	mux.HandleFunc("POST /app/h/{household}/lists", h.inHousehold(h.appCreateList))
	mux.HandleFunc("GET /app/h/{household}/l/{list}", h.inHousehold(h.appList))
	mux.HandleFunc("GET /app/h/{household}/l/{list}/rows", h.inHousehold(h.appListRows))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/add", h.inHousehold(h.appAdd))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/check/{entry}", h.inHousehold(h.appCheck))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/remove/{entry}", h.inHousehold(h.appRemove))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/clear", h.inHousehold(h.appClear))
	mux.HandleFunc("GET /app/h/{household}/l/{list}/suggest", h.inHousehold(h.appSuggest))
	mux.HandleFunc("GET /app/h/{household}/l/{list}/edit/{entry}", h.inHousehold(h.appEditForm))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/edit/{entry}", h.inHousehold(h.appEdit))
	mux.HandleFunc("GET /app/h/{household}/events", h.inHousehold(h.appEvents))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/rename", h.inHousehold(h.appRenameList))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/share", h.inHousehold(h.appShareList))
	mux.HandleFunc("POST /app/h/{household}/l/{list}/archive", h.inHousehold(h.appArchiveList))
	h.mountHomes(mux)
	h.mountTrips(mux)
	h.mountFamily(mux)
	h.mountHistory(mux)
}

// member requires a signed-in browser; a POST must carry the session's CSRF
// token. A browser without one is sent to the sign-in page.
func (h *Web) member(fn func(http.ResponseWriter, *http.Request, *auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := h.members.From(r)
		if sess != nil && sess.Credential != "" && !h.svc.CredentialLive(r.Context(), sess.Credential) {
			// the phone or passkey that signed this browser in was removed: the browser goes with it
			h.members.End(w, r)
			sess = nil
		}
		if sess == nil {
			switch {
			case r.Header.Get("HX-Request") == "true":
				// a fragment or a form of a page whose session is gone (a restart, a month
				// away): the page goes to the sign-in, it does not get that page swapped
				// into its rows
				w.Header().Set("HX-Redirect", "/app")
				w.WriteHeader(http.StatusUnauthorized)
			case strings.HasSuffix(r.URL.Path, "/events"):
				w.WriteHeader(http.StatusUnauthorized)
			case r.Method == http.MethodGet:
				http.Redirect(w, r, "/app", http.StatusSeeOther)
			default:
				http.Redirect(w, r, "/app", http.StatusSeeOther)
			}
			return
		}
		if r.Method != http.MethodGet {
			capBody(w, r, formBytes)
		}
		if r.Method != http.MethodGet && !auth.CheckCSRF(r, sess) {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		fn(w, r, sess)
	}
}

// inHousehold is member plus the household in the path, which the person
// must belong to; anything else is a 404.
func (h *Web) inHousehold(fn func(http.ResponseWriter, *http.Request, *auth.Session, domain.Scope)) http.HandlerFunc {
	return h.member(func(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
		sc, err := h.svc.MemberScope(r.Context(), sess.User, r.PathValue("household"))
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				h.trouble(w, r, http.StatusNotFound, "That is not here, or not any more.")
				return
			}
			h.fail(w, r, err)
			return
		}
		http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure follows server.base_url's scheme
			Name: householdCookie, Value: sc.HouseholdID, Path: "/app", HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode, Expires: h.now().Add(auth.MemberTTL),
		})
		fn(w, r, sess, sc)
	})
}

func (h *Web) memberPage(r *http.Request, sess *auth.Session, sc domain.Scope, title, nav string) (page, error) {
	hs, err := h.svc.WebHouseholds(r.Context(), sess.User)
	if err != nil {
		return page{}, err
	}
	lists, err := h.svc.WebLists(r.Context(), sc)
	if err != nil {
		return page{}, err
	}
	p := page{Lang: h.lang(r), Title: title, Member: true, Nav: nav, CSRF: sess.CSRF, Households: hs, Household: sc.HouseholdID, Live: true, Lists: lists, Posted: r.PostForm, Path: r.URL.RequestURI()}
	if hh, err := h.svc.Household(r.Context(), sc); err == nil {
		if zone, err := time.LoadLocation(hh.Timezone); err == nil {
			p.Zone = zone
		}
	}
	return p, nil
}

func (h *Web) fragment(w http.ResponseWriter, r *http.Request, name string, p page) {
	body, err := h.renderBytes(name, p)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(body)
}

// appEvents tells an open page that its household changed, as server-sent
// events: one "changed" per change, nothing about what changed, so the page
// asks for its rows again as the person it is signed in as. A comment every
// 25 s keeps a proxy from closing a quiet stream.
func (h *Web) appEvents(w http.ResponseWriter, r *http.Request, _ *auth.Session, sc domain.Scope) {
	rc := http.NewResponseController(w)
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		http.Error(w, "no stream", http.StatusNotImplemented)
		return
	}
	changes, done := h.svc.Watch(sc.HouseholdID)
	defer done()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "retry: 3000\n\n")
	_ = rc.Flush()
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-changes:
			if _, err := io.WriteString(w, "event: changed\ndata: 1\n\n"); err != nil {
				return
			}
		case <-beat.C:
			if _, err := io.WriteString(w, ": still here\n\n"); err != nil {
				return
			}
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

func (h *Web) appProblem(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, domain.ErrNotFound) {
		h.trouble(w, r, http.StatusNotFound, "That is not here, or not any more.")
		return
	}
	h.fail(w, r, err)
}

// back sends a plain form back to where it came from in the household, or
// to the page given.
func (h *Web) back(w http.ResponseWriter, r *http.Request, sc domain.Scope, fallback string) {
	to := "/app/h/" + sc.HouseholdID + "/" + fallback
	if ref := r.Referer(); strings.Contains(ref, "/app/h/"+sc.HouseholdID+"/") {
		if i := strings.Index(ref, "/app/"); i >= 0 {
			to = ref[i:]
		}
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// problem answers a write that the service refused: a 404 for what is not
// the person's, a 403 for a role, the page again with the message otherwise.
func (h *Web) problem(w http.ResponseWriter, r *http.Request, err error, again func(string)) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, domain.ErrNotFound):
		h.trouble(w, r, http.StatusNotFound, "That is not here, or not any more.")
	case errors.Is(err, domain.ErrForbidden):
		h.trouble(w, r, http.StatusForbidden, "Only an owner of the household can do that.")
	case errors.Is(err, domain.ErrConflict):
		h.trouble(w, r, http.StatusConflict, "That was done already, or cannot be done now.")
	default:
		var ve domain.ErrValidation
		if errors.As(err, &ve) && again != nil {
			again(ve.Msg)
			return true
		}
		h.fail(w, r, err)
	}
	return true
}
