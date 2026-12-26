package web

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"github.com/w4jnl/doma/internal/auth"
	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/service"
)

// Family: members, invites, guest links and the person's own devices.

func (h *Web) mountFamily(mux *http.ServeMux) {
	mux.HandleFunc("GET /app/h/{household}/family", h.inHousehold(h.appFamily))
	mux.HandleFunc("POST /app/h/{household}/family/invite", h.inHousehold(h.appInvite))
	mux.HandleFunc("POST /app/h/{household}/family/invites/{id}/revoke", h.inHousehold(h.appRevokeInvite))
	mux.HandleFunc("POST /app/h/{household}/family/guests", h.inHousehold(h.appGuestLink))
	mux.HandleFunc("POST /app/h/{household}/family/guests/{id}/revoke", h.inHousehold(h.appRevokeGuest))
	mux.HandleFunc("POST /app/h/{household}/family/members/{person}/remove", h.inHousehold(h.appRemoveMember))
	mux.HandleFunc("POST /app/h/{household}/family/devices/{id}/revoke", h.inHousehold(h.appRevokeDevice))
}

type familyData struct {
	Base      string
	Household *domain.Household
	Members   []domain.Member
	Invites   []domain.Invite
	Guests    []service.GuestLink
	Devices   []domain.Credential
	Homes     []service.WebHome
	Lists     []service.WebList
	Owner     bool
	Me        string
	// Credential is the one this browser is signed in with; SignedInBy names the
	// phone when that is a phone's key, which is not this browser's to remove.
	Credential string
	SignedInBy string
	// Arm is what was asked for and waits for its second word: "member:<id>",
	// "invite:<id>", "guest:<id>" or "device:<id>".
	Arm   string
	Error string
}

func (h *Web) appFamily(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	h.renderFamily(w, r, sess, sc, http.StatusOK, "")
}

func (h *Web) renderFamily(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope, status int, problem string) {
	ctx := r.Context()
	hh, err := h.svc.Household(ctx, sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	members, err := h.svc.Members(ctx, sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	me, err := h.svc.Me(ctx, sess.User)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d := familyData{Base: "/app/h/" + sc.HouseholdID, Household: hh, Members: members, Devices: me.Credentials, Owner: sc.Role == domain.RoleOwner, Me: sess.User, Credential: sess.Credential, Arm: r.URL.Query().Get("arm"), Error: problem}
	for _, c := range me.Credentials {
		if c.ID == sess.Credential && c.Kind == domain.KindDeviceKey {
			d.SignedInBy = c.Label
			if d.SignedInBy == "" {
				d.SignedInBy = c.Platform
			}
		}
	}
	if d.Owner {
		if d.Invites, err = h.svc.Invites(ctx, sc); err != nil {
			h.fail(w, r, err)
			return
		}
		if d.Guests, err = h.svc.Guests(ctx, sc); err != nil {
			h.fail(w, r, err)
			return
		}
		if d.Homes, err = h.svc.WebHomes(ctx, sc); err != nil {
			h.fail(w, r, err)
			return
		}
		lists, err := h.svc.WebLists(ctx, sc)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		for _, l := range lists {
			if !l.Personal {
				d.Lists = append(d.Lists, l)
			}
		}
	}
	p, err := h.memberPage(r, sess, sc, "Family", "family")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p.Hears = r.Method == http.MethodGet
	p.Data = d
	h.render(w, status, "app_family", p)
}

type linkData struct {
	Title string
	What  string
	URL   string
	QR    template.HTML
	Back  string
}

// showLink is the page after an invite or a guest link was made: the QR and
// the link, shown once.
func (h *Web) showLink(w http.ResponseWriter, r *http.Request, sc domain.Scope, title, what, link string) {
	svg, err := qrSVG(link)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	h.render(w, http.StatusOK, "app_link", page{Lang: h.lang(r), Title: title, Member: true, Nav: "family", CSRF: h.members.From(r).CSRF, Household: sc.HouseholdID, Data: linkData{Title: title, What: what, URL: link, QR: template.HTML(svg), Back: "/app/h/" + sc.HouseholdID + "/family"}}) //nolint:gosec // G203: our own QR
}

func (h *Web) appInvite(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	role := domain.RoleMember
	if r.PostFormValue("role") == "owner" {
		role = domain.RoleOwner
	}
	inv, err := h.svc.CreateInvite(r.Context(), sc, role)
	if h.problem(w, r, err, func(msg string) { h.renderFamily(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	l := h.lang(r)
	h.showLink(w, r, sc, "Invite", translate(l, "Show this to the new member, or send them the link. It works once, as %s, for %d days.", translate(l, string(role)), h.InviteDays), inv.URL)
}

func (h *Web) appRevokeInvite(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if h.problem(w, r, h.svc.RevokeInvite(r.Context(), sc, r.PathValue("id")), nil) {
		return
	}
	h.back(w, r, sc, "family")
}

func (h *Web) appGuestLink(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	days, _ := strconv.Atoi(r.PostFormValue("days"))
	g, err := h.svc.CreateGuestLink(r.Context(), sc, r.PostFormValue("home"), r.PostFormValue("list"), strings.TrimSpace(r.PostFormValue("label")), days)
	if h.problem(w, r, err, func(msg string) { h.renderFamily(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	l := h.lang(r)
	h.showLink(w, r, sc, "Guest link", translate(l, "Send this to %s. It opens one home and one list until %s.", g.Link.Label, dateIn(l, g.Link.ExpiresAt)), g.URL)
}

func (h *Web) appRevokeGuest(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if h.problem(w, r, h.svc.RevokeGuest(r.Context(), sc, r.PathValue("id")), nil) {
		return
	}
	h.back(w, r, sc, "family")
}

func (h *Web) appRemoveMember(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	err := h.svc.RemoveMember(r.Context(), sc, r.PathValue("person"))
	if h.problem(w, r, err, func(msg string) { h.renderFamily(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	h.back(w, r, sc, "family")
}

func (h *Web) appRevokeDevice(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	id := r.PathValue("id")
	if h.problem(w, r, h.svc.RevokeCredential(r.Context(), sess.User, id), nil) {
		return
	}
	if id == sess.Credential {
		// the browser revoked what signed it in
		h.members.End(w, r)
		http.Redirect(w, r, "/app", http.StatusSeeOther)
		return
	}
	h.back(w, r, sc, "family")
}
