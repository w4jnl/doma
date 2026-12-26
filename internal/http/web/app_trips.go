package web

import (
	"net/http"
	"time"

	"github.com/w4jnl/doma/internal/auth"
	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/service"
)

// Trips: the upcoming and the past, planning one, and one trip's Bring, Buy,
// Check on arrival, Arrived and Cancel.

func (h *Web) mountTrips(mux *http.ServeMux) {
	mux.HandleFunc("GET /app/h/{household}/trips", h.inHousehold(h.appTrips))
	mux.HandleFunc("POST /app/h/{household}/trips", h.inHousehold(h.appPlanTrip))
	mux.HandleFunc("GET /app/h/{household}/trip/{trip}", h.inHousehold(h.appTrip))
	mux.HandleFunc("POST /app/h/{household}/trip/{trip}/arrived", h.inHousehold(h.appArrive))
	mux.HandleFunc("POST /app/h/{household}/trip/{trip}/cancel", h.inHousehold(h.appCancelTrip))
	mux.HandleFunc("POST /app/h/{household}/trip/{trip}/add/{item}", h.inHousehold(h.appTripAdd))
}

type tripsData struct {
	Base     string
	Trips    []service.WebTrip
	Homes    []service.WebHome
	Lists    []service.WebList
	Today    string
	Error    string
	Upcoming []service.WebTrip
	Past     []service.WebTrip
}

func (h *Web) appTrips(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	h.renderTrips(w, r, sess, sc, http.StatusOK, "")
}

func (h *Web) renderTrips(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope, status int, problem string) {
	trips, err := h.svc.WebTrips(r.Context(), sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	homes, err := h.svc.WebHomes(r.Context(), sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	lists, err := h.svc.WebLists(r.Context(), sc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var shopping []service.WebList
	for _, l := range lists {
		if !l.Personal && !l.IsTasks() {
			shopping = append(shopping, l)
		}
	}
	d := tripsData{Base: "/app/h/" + sc.HouseholdID, Trips: trips, Homes: homes, Lists: shopping, Error: problem}
	for _, t := range trips {
		if t.Open() {
			d.Upcoming = append(d.Upcoming, t)
		} else {
			d.Past = append(d.Past, t)
		}
	}
	p, err := h.memberPage(r, sess, sc, "Trip", "trips")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	now := h.now()
	if p.Zone != nil {
		now = now.In(p.Zone)
	}
	d.Today = now.Format("2006-01-02")
	p.Hears = r.Method == http.MethodGet
	p.Data = d
	h.render(w, status, "app_trips", p)
}

func (h *Web) appPlanTrip(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	// the day is the household's: its midnight, as a phone at home would store it
	zone := time.UTC
	if hh, err := h.svc.Household(r.Context(), sc); err == nil {
		if z, err := time.LoadLocation(hh.Timezone); err == nil {
			zone = z
		}
	}
	day, err := time.ParseInLocation("2006-01-02", r.PostFormValue("date"), zone)
	if err != nil {
		h.renderTrips(w, r, sess, sc, http.StatusUnprocessableEntity, "Give the day of the trip.")
		return
	}
	id, err := h.svc.WebPlanTrip(r.Context(), sc, sess.Credential, r.PostFormValue("from"), r.PostFormValue("to"), domain.Millis(day), r.PostFormValue("list"))
	if h.problem(w, r, err, func(msg string) { h.renderTrips(w, r, sess, sc, http.StatusUnprocessableEntity, msg) }) {
		return
	}
	http.Redirect(w, r, "/app/h/"+sc.HouseholdID+"/trip/"+id, http.StatusSeeOther)
}

type tripData struct {
	Base string
	Page string
	View *service.WebTripView
	// Arm is what was asked for and waits for its second word: arrive or cancel.
	Arm string
}

func (h *Web) appTrip(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	view, err := h.svc.WebTrip(r.Context(), sc, r.PathValue("trip"))
	if err != nil {
		h.problem(w, r, err, nil)
		return
	}
	p, err := h.memberPage(r, sess, sc, view.Trip.FromName+" to "+view.Trip.ToName, "trips")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p.Hears = r.Method == http.MethodGet
	p.Data = tripData{Base: "/app/h/" + sc.HouseholdID, Page: "/app/h/" + sc.HouseholdID + "/trip/" + view.Trip.ID, View: view, Arm: r.URL.Query().Get("arm")}
	h.render(w, http.StatusOK, "app_trip", p)
}

func (h *Web) appArrive(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if h.problem(w, r, h.svc.WebArrive(r.Context(), sc, sess.Credential, r.PathValue("trip")), nil) {
		return
	}
	http.Redirect(w, r, "/app/h/"+sc.HouseholdID+"/trips", http.StatusSeeOther)
}

func (h *Web) appCancelTrip(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if h.problem(w, r, h.svc.WebCancelTrip(r.Context(), sc, sess.Credential, r.PathValue("trip")), nil) {
		return
	}
	http.Redirect(w, r, "/app/h/"+sc.HouseholdID+"/trips", http.StatusSeeOther)
}

func (h *Web) appTripAdd(w http.ResponseWriter, r *http.Request, sess *auth.Session, sc domain.Scope) {
	if h.problem(w, r, h.svc.WebAddToList(r.Context(), sc, sess.Credential, r.PathValue("trip"), r.PathValue("item")), nil) {
		return
	}
	h.back(w, r, sc, "trip/"+r.PathValue("trip"))
}
