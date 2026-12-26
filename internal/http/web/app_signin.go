package web

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/w4jnl/doma/internal/auth"
	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/service"
)

// Signing a browser in: the code a phone scans, the wait for its word, and
// the two passkey ceremonies.

// ceremony is a passkey registration or sign-in between its begin and finish.
type ceremony struct {
	sd       webauthn.SessionData
	personID string
	exp      time.Time
}

type signInData struct {
	QR   template.HTML
	Link string
	// Token is what the page polls with.
	Token string
}

// appRoot is /app: the household in front for a signed-in browser, the
// sign-in page for any other.
func (h *Web) appRoot(w http.ResponseWriter, r *http.Request) {
	if sess := h.members.From(r); sess != nil {
		hs, err := h.svc.WebHouseholds(r.Context(), sess.User)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if len(hs) == 0 {
			h.render(w, http.StatusOK, "app_none", page{Lang: h.lang(r), Title: "doma", Bare: true, CSRF: sess.CSRF})
			return
		}
		pick := hs[0].ID
		if c, err := r.Cookie(householdCookie); err == nil {
			for _, x := range hs {
				if x.ID == c.Value {
					pick = x.ID
				}
			}
		}
		http.Redirect(w, r, "/app/h/"+pick+"/lists", http.StatusSeeOther)
		return
	}
	token, err := h.svc.NewVouch()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	link := h.svc.BaseURL() + "/app/v/" + token
	svg, err := qrSVG(link)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, http.StatusOK, "app_signin", page{Lang: h.lang(r), Title: "Sign in", Bare: true, Live: true, Passkeys: h.svc.PasskeysEnabled(), Data: signInData{QR: template.HTML(svg), Link: link, Token: token}}) //nolint:gosec // G203: our own QR
}

// appWait is what the sign-in page polls: nothing yet, the session once the
// phone vouched, or a refresh when the code is gone.
func (h *Web) appWait(w http.ResponseWriter, r *http.Request) {
	personID, credentialID, ok := h.svc.TakeVouch(r.PathValue("token"))
	switch {
	case !ok:
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Refresh", "true")
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/app", http.StatusSeeOther)
	case personID == "":
		w.WriteHeader(http.StatusNoContent)
	default:
		if _, err := h.members.StartMember(w, personID, credentialID); err != nil {
			h.fail(w, r, err)
			return
		}
		h.log.Info("member signed in by the phone", "person", personID)
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Redirect", "/app")
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/app", http.StatusSeeOther)
	}
}

// vouchData is the vouch page: the link as the code carries it and the app
// link that hands it to doma.
type vouchData struct {
	Link string
	// AppLink is doma://vouch/<host>#<code>; html/template would otherwise
	// refuse the scheme. The host is base_url's and the code is base64url and
	// ours; the code rides in the fragment, which never reaches a log.
	AppLink template.URL
}

// appVouchPage is where a phone's camera lands when it reads the code with
// something other than doma: a button that opens doma on it, and the words
// for scanning it there instead.
func (h *Web) appVouchPage(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	host := h.host()
	h.render(w, http.StatusOK, "app_vouch", page{Lang: h.lang(r), Title: "Sign in", Bare: true, Data: vouchData{
		Link:    h.svc.BaseURL() + "/app/v/" + token,
		AppLink: template.URL("doma://vouch/" + host + "#" + token), //nolint:gosec // G203: see vouchData
	}})
}

func (h *Web) appSignOut(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	h.members.End(w, r)
	http.Redirect(w, r, "/app", http.StatusSeeOther)
}

func (h *Web) putCeremony(w http.ResponseWriter, c ceremony) error {
	id, err := auth.NewToken()
	if err != nil {
		return err
	}
	c.exp = h.now().Add(ceremonyTTL)
	h.cerMu.Lock()
	for k, v := range h.ceremonies {
		if v.exp.Before(h.now()) {
			delete(h.ceremonies, k)
		}
	}
	h.ceremonies[id] = c
	h.cerMu.Unlock()
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure follows server.base_url's scheme
		Name: ceremonyCookie, Value: id, Path: "/app/passkey", HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteStrictMode, Expires: c.exp,
	})
	return nil
}

func (h *Web) takeCeremony(r *http.Request) (ceremony, bool) {
	c, err := r.Cookie(ceremonyCookie)
	if err != nil || c.Value == "" {
		return ceremony{}, false
	}
	h.cerMu.Lock()
	defer h.cerMu.Unlock()
	cer, ok := h.ceremonies[c.Value]
	delete(h.ceremonies, c.Value)
	if !ok || cer.exp.Before(h.now()) {
		return ceremony{}, false
	}
	return cer, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *Web) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	opts, sd, err := h.svc.BeginPasskeyLogin()
	if err != nil {
		h.passkeyError(w, err)
		return
	}
	if err := h.putCeremony(w, ceremony{sd: *sd}); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

func (h *Web) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	cer, ok := h.takeCeremony(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The sign-in took too long. Try again."})
		return
	}
	personID, credentialID, err := h.svc.FinishPasskeyLogin(r.Context(), cer.sd, r)
	if err != nil {
		h.log.Info("passkey sign-in refused", "err", err)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "That passkey is not known here."})
		return
	}
	if _, err := h.members.StartMember(w, personID, credentialID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.log.Info("member signed in by a passkey", "person", personID)
	writeJSON(w, http.StatusOK, map[string]string{"to": "/app"})
}

func (h *Web) passkeyRegisterBegin(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	opts, sd, err := h.svc.BeginPasskeyRegistration(r.Context(), sess.User)
	if err != nil {
		h.passkeyError(w, err)
		return
	}
	if err := h.putCeremony(w, ceremony{sd: *sd, personID: sess.User}); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

func (h *Web) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	cer, ok := h.takeCeremony(r)
	if !ok || cer.personID != sess.User {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "That took too long. Try again."})
		return
	}
	id, err := h.svc.FinishPasskeyRegistration(r.Context(), sess.User, browserLabel(r.UserAgent()), cer.sd, r)
	if err != nil {
		var ve domain.ErrValidation
		if errors.As(err, &ve) {
			h.log.Info("passkey refused", "err", err)
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The browser's answer was not a passkey for this doma."})
			return
		}
		h.fail(w, r, err)
		return
	}
	// the browser's session is the passkey's from now on
	if _, err := h.members.StartMember(w, sess.User, id); err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"to": r.Referer()})
}

func (h *Web) passkeyError(w http.ResponseWriter, err error) {
	if errors.Is(err, service.ErrNoPasskeys) {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "Passkeys need the server's address set."})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
}

// browserLabel names a passkey after its browser: "Safari on Mac".
func browserLabel(ua string) string {
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/"), strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	device := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		device = "iPhone"
	case strings.Contains(ua, "iPad"):
		device = "iPad"
	case strings.Contains(ua, "Macintosh"):
		device = "Mac"
	case strings.Contains(ua, "Windows"):
		device = "Windows"
	case strings.Contains(ua, "Android"):
		device = "Android"
	case strings.Contains(ua, "Linux"):
		device = "Linux"
	}
	if device == "" {
		return browser
	}
	return browser + " on " + device
}

func (h *Web) offerPasskey(r *http.Request, sess *auth.Session) bool {
	if !h.svc.PasskeysEnabled() {
		return false
	}
	me, err := h.svc.Me(r.Context(), sess.User)
	if err != nil {
		return false
	}
	for _, c := range me.Credentials {
		if c.ID == sess.Credential {
			return c.Kind != domain.KindPasskey
		}
	}
	return false
}
