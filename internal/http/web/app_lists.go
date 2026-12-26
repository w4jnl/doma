package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/w4jnl/doma/internal/auth"
	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/service"
)

// The lists overview and one list: its rows, the add field with its matches,
// Edit in the row, and the list's own settings.

type listsData struct {
	Base  string
	Lists []service.WebList
	// OfferPasskey is set while the browser is signed in by the phone and
	// has no passkey of its own yet.
	OfferPasskey bool
	Error        string
}

func (h *Web) appLists(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	h.renderLists(w, r, sess, sc, http.StatusOK, "")
}

func (h *Web) renderLists(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope, status int, problem string) {
	lists, err := h.svc.WebLists(r.Context(), sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p, err := h.memberPage(r, sess, sc, "Lists", "lists")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p.Passkeys = h.svc.PasskeysEnabled()
	p.Data = listsData{Base: "/app/h/" + sc.HouseholdID, Lists: lists, OfferPasskey: h.offerPasskey(r, sess), Error: problem}
	h.render(w, status, "app_lists", p)
}

func (h *Web) appCreateList(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	personal := r.PostFormValue("who") == "me"
	tasks := r.PostFormValue("what") == "tasks"
	id, err := h.svc.WebCreateList(r.Context(), sc, sess.Credential, name, personal, tasks)
	if err != nil {
		var ve domain.ErrValidation
		if errors.As(err, &ve) {
			h.renderLists(w, r, sess, sc, http.StatusUnprocessableEntity, ve.Msg)
			return
		}
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, "/app/h/"+sc.HouseholdID+"/l/"+id, http.StatusSeeOther)
}

type listData struct {
	// Base is the list's path, which its forms post under.
	Base string
	View *service.WebListView
	// Lists and Household are the sidebar's, sent along with the rows so its
	// counts follow the list.
	Lists     []service.WebList
	Household string
	// Colours are the six a list may wear; Arm is what was asked for and waits
	// for its second word (archive, share or clear); Error is what a rename
	// was refused for; Text is what was typed when an add was refused.
	Colours []string
	Arm     string
	Error   string
	Text    string
}

// suggestData is what the catalog offers for the typed text.
type suggestData struct {
	Base    string
	Matches []service.WebMatch
	// Tasks says the list is of things to do, whose matches were last done, not bought.
	Tasks bool
}

// editData is one row as a field holding its line.
type editData struct {
	Base  string
	ID    string
	Line  string
	Error string
}

func (h *Web) appList(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	h.renderListPage(w, r, sess, sc, http.StatusOK, "")
}

// renderListPage is the list's page; typed is what an add was refused with, put back in the field.
func (h *Web) renderListPage(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope, status int, problem string, typed ...string) {
	view, err := h.svc.WebList(r.Context(), sc, r.PathValue("list"))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			h.trouble(w, r, http.StatusNotFound, "That is not here, or not any more.")
			return
		}
		h.fail(w, r, err)
		return
	}
	p, err := h.memberPage(r, sess, sc, view.List.Name, "lists")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p.Current = view.List.ID
	p.Data = listData{Base: listBase(sc, r), View: view, Colours: service.ListColours(), Arm: r.URL.Query().Get("arm"), Error: problem, Text: strings.Join(typed, "")}
	h.render(w, status, "app_list", p)
}

func listBase(sc domain.Scope, r *http.Request) string {
	return "/app/h/" + sc.HouseholdID + "/l/" + r.PathValue("list")
}

// appListRows is the polled fragment, with an ETag so a quiet list costs a 304.
func (h *Web) appListRows(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	h.appFragment(w, r, sess, sc, "_app_rows")
}

// appFragment answers with a part of the list's page; refused is the reason and the typed
// text of an add that was turned down, shown with the field.
func (h *Web) appFragment(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope, name string, refused ...string) {
	view, err := h.svc.WebList(r.Context(), sc, r.PathValue("list"))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			h.trouble(w, r, http.StatusNotFound, "That is not here, or not any more.")
			return
		}
		h.fail(w, r, err)
		return
	}
	lists, err := h.svc.WebLists(r.Context(), sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	data := listData{Base: listBase(sc, r), View: view, Lists: lists, Household: sc.HouseholdID, Arm: r.URL.Query().Get("arm")}
	if len(refused) == 2 {
		data.Error, data.Text = refused[0], refused[1]
	}
	body, err := h.renderBytes(name, page{Lang: h.lang(r), Member: true, CSRF: sess.CSRF, Data: data})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodGet && r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// appAfter answers a change: htmx gets the fragment, a plain form the page.
func (h *Web) appAfter(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope, name string) {
	if r.Header.Get("HX-Request") == "true" {
		h.appFragment(w, r, sess, sc, name)
		return
	}
	http.Redirect(w, r, listBase(sc, r), http.StatusSeeOther)
}

func (h *Web) appAdd(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	text := strings.TrimSpace(r.PostFormValue("text"))
	if err := h.svc.WebAdd(r.Context(), sc, sess.Credential, r.PathValue("list"), text); err != nil {
		var ve domain.ErrValidation
		if !errors.As(err, &ve) {
			h.appProblem(w, r, err)
			return
		}
		// refused: the reason beside the field, and what was typed still in it
		if r.Header.Get("HX-Request") == "true" {
			h.appFragment(w, r, sess, sc, "_app_panel", ve.Msg, text)
			return
		}
		h.renderListPage(w, r, sess, sc, http.StatusUnprocessableEntity, ve.Msg, text)
		return
	}
	h.appAfter(w, r, sess, sc, "_app_panel")
}

func (h *Web) appCheck(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if err := h.svc.WebToggle(r.Context(), sc, sess.Credential, r.PathValue("list"), r.PathValue("entry")); err != nil && !errors.Is(err, domain.ErrNotFound) {
		h.appProblem(w, r, err)
		return
	}
	h.appAfter(w, r, sess, sc, "_app_rows")
}

func (h *Web) appRemove(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if err := h.svc.WebRemove(r.Context(), sc, sess.Credential, r.PathValue("list"), r.PathValue("entry")); err != nil && !errors.Is(err, domain.ErrNotFound) {
		h.appProblem(w, r, err)
		return
	}
	h.appAfter(w, r, sess, sc, "_app_rows")
}

func (h *Web) appClear(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if err := h.svc.WebClear(r.Context(), sc, sess.Credential, r.PathValue("list")); err != nil {
		h.appProblem(w, r, err)
		return
	}
	h.appAfter(w, r, sess, sc, "_app_rows")
}

func (h *Web) appRenameList(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	err := h.svc.WebRenameList(r.Context(), sc, sess.Credential, r.PathValue("list"), r.PostFormValue("name"), r.PostFormValue("colour"))
	if h.problem(w, r, err, func(msg string) { h.renderListPage(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	http.Redirect(w, r, listBase(sc, r), http.StatusSeeOther)
}

func (h *Web) appShareList(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	id, err := h.svc.WebShareList(r.Context(), sc, sess.Credential, r.PathValue("list"))
	if h.problem(w, r, err, func(msg string) { h.renderListPage(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	http.Redirect(w, r, "/app/h/"+sc.HouseholdID+"/l/"+id, http.StatusSeeOther)
}

func (h *Web) appArchiveList(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	err := h.svc.WebArchiveList(r.Context(), sc, sess.Credential, r.PathValue("list"))
	if h.problem(w, r, err, func(msg string) { h.renderListPage(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	http.Redirect(w, r, "/app/h/"+sc.HouseholdID+"/lists", http.StatusSeeOther)
}

// appSuggest is the catalog's matches for what is being typed, as rows under
// the add field; nothing typed, nothing shown.
func (h *Web) appSuggest(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	matches, tasks, err := h.svc.WebSuggest(r.Context(), sc, r.PathValue("list"), r.URL.Query().Get("text"))
	if err != nil {
		h.appProblem(w, r, err)
		return
	}
	h.fragment(w, r, "_app_suggest", page{Lang: h.lang(r), Member: true, CSRF: sess.CSRF, Data: suggestData{Base: listBase(sc, r), Matches: matches, Tasks: tasks}})
}

// appEditForm turns one row into a field holding the line as it would be typed.
func (h *Web) appEditForm(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	view, err := h.svc.WebList(r.Context(), sc, r.PathValue("list"))
	if err != nil {
		h.appProblem(w, r, err)
		return
	}
	for _, e := range view.Entries {
		if e.ID == r.PathValue("entry") && !e.Checked {
			h.fragment(w, r, "_app_edit", page{Lang: h.lang(r), Member: true, CSRF: sess.CSRF, Data: editData{Base: listBase(sc, r), ID: e.ID, Line: service.EntryLine(e)}})
			return
		}
	}
	h.trouble(w, r, http.StatusNotFound, "That is not here, or not any more.")
}

func (h *Web) appEdit(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	text := strings.TrimSpace(r.PostFormValue("text"))
	if err := h.svc.WebEdit(r.Context(), sc, sess.Credential, r.PathValue("list"), r.PathValue("entry"), text); err != nil {
		var ve domain.ErrValidation
		if !errors.As(err, &ve) && !errors.Is(err, domain.ErrNotFound) {
			h.appProblem(w, r, err)
			return
		}
		if errors.As(err, &ve) && r.Header.Get("HX-Request") == "true" {
			// refused: the row stays a field, with the reason and what was typed
			w.Header().Set("HX-Retarget", "[data-editing]")
			w.Header().Set("HX-Reswap", "outerHTML")
			h.fragment(w, r, "_app_edit", page{Lang: h.lang(r), Member: true, CSRF: sess.CSRF, Data: editData{Base: listBase(sc, r), ID: r.PathValue("entry"), Line: text, Error: ve.Msg}})
			return
		}
	}
	h.appAfter(w, r, sess, sc, "_app_rows")
}
