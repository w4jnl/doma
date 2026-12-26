package http_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/w4jnl/doma/internal/domain"
	"github.com/w4jnl/doma/internal/service"
)

// The web client: a browser signed in by the phone, then by a passkey, reading
// and writing the family's lists, and seeing nothing of another household or
// of another member's personal list.

// browser is one browser with its cookies, which never follows a redirect.
type browser struct {
	t    *testing.T
	base string
	c    *http.Client
}

func newBrowser(t *testing.T, base string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, base: base, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// reply is what a browser call gives back: the status, the headers and the body, closed.
type reply struct {
	StatusCode int
	Header     http.Header
}

func (b *browser) do(method, path string, body io.Reader, headers map[string]string) (reply, string) {
	b.t.Helper()
	req, err := http.NewRequest(method, b.base+path, body)
	if err != nil {
		b.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return reply{StatusCode: res.StatusCode, Header: res.Header}, string(raw)
}

func (b *browser) get(path string) (reply, string) {
	return b.do(http.MethodGet, path, nil, nil)
}

func (b *browser) form(path string, form url.Values) (reply, string) {
	return b.do(http.MethodPost, path, strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
}

func (b *browser) htmx(path string, csrf string, form url.Values) (reply, string) {
	return b.do(http.MethodPost, path, strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded", "HX-Request": "true", "X-CSRF-Token": csrf})
}

var (
	vouchLink = regexp.MustCompile(`/app/v/([A-Za-z0-9_-]+)`)
	csrfMeta  = regexp.MustCompile(`<meta name="csrf" content="([^"]+)"`)
)

// signInByPhone shows the code to the phone client, which vouches, and
// returns the browser signed in with its CSRF token.
func signInByPhone(t *testing.T, s *suite, phone interface {
	Do(ctx context.Context, method, path string, body, out any) error
}) (*browser, string) {
	t.Helper()
	b := newBrowser(t, s.srv.URL)
	res, body := b.get("/app")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /app: %d", res.StatusCode)
	}
	m := vouchLink.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no code on the sign-in page: %s", body)
	}
	token := m[1]
	if res, _ := b.get("/app/wait/" + token); res.StatusCode != http.StatusNoContent {
		t.Fatalf("waiting: %d", res.StatusCode)
	}
	if err := phone.Do(context.Background(), http.MethodPost, "/api/v1/vouch", map[string]string{"token": token}, nil); err != nil {
		t.Fatalf("vouch: %v", err)
	}
	res, _ = b.get("/app/wait/" + token)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/app" {
		t.Fatalf("after the vouch: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = b.get("/app")
	if res.StatusCode != http.StatusSeeOther || !strings.HasSuffix(res.Header.Get("Location"), "/lists") {
		t.Fatalf("/app signed in: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	_, body = b.get(res.Header.Get("Location"))
	cm := csrfMeta.FindStringSubmatch(body)
	if cm == nil {
		t.Fatal("no csrf meta on the lists page")
	}
	return b, cm[1]
}

func TestWebClientSignsInByThePhoneAndWorksTheLists(t *testing.T) {
	s := newSuite(t)
	// an unknown or used code is a 404 to the phone
	if err := s.a.owner.Do(context.Background(), http.MethodPost, "/api/v1/vouch", map[string]string{"token": "nope"}, nil); status(err) != http.StatusNotFound {
		t.Errorf("vouch with a strange code: %v", err)
	}
	b, csrf := signInByPhone(t, s, s.a.owner)
	lists := "/app/h/" + s.a.id + "/lists"
	res, body := b.get(lists)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Household") {
		t.Fatalf("lists page: %d", res.StatusCode)
	}
	if !strings.Contains(body, "Add a passkey") {
		t.Errorf("a browser signed in by the phone is offered a passkey")
	}
	// the other household is a 404, as everywhere
	if res, _ := b.get("/app/h/" + s.b.id + "/lists"); res.StatusCode != http.StatusNotFound {
		t.Errorf("another household's lists: %d", res.StatusCode)
	}
	// a form without the token is refused
	if res, _ := b.form(lists, url.Values{"name": {"Weekend"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("create without csrf: %d", res.StatusCode)
	}
	// a new tasks list, then a personal one
	res, _ = b.form(lists, url.Values{"_csrf": {csrf}, "name": {"Chores"}, "who": {"household"}, "what": {"tasks"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("create list: %d", res.StatusCode)
	}
	chores := res.Header.Get("Location")
	res, _ = b.form(lists, url.Values{"_csrf": {csrf}, "name": {"Secret"}, "who": {"me"}, "what": {"shopping"}})
	secret := res.Header.Get("Location")
	_, body = b.get(lists)
	if !strings.Contains(body, "Chores") || !strings.Contains(body, "Secret") || !strings.Contains(body, "tasks") {
		t.Errorf("the overview lacks the new lists: %s", body)
	}
	// the list page: add, strike, not needed, clear; htmx answers with the fragment
	res, body = b.htmx(chores+"/add", csrf, url.Values{"text": {"stofzuigen"}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "stofzuigen") || !strings.Contains(body, `id="panel"`) {
		t.Fatalf("add: %d %s", res.StatusCode, body)
	}
	res, body = b.htmx(chores+"/add", csrf, url.Values{"text": {"planten water geven"}})
	if !strings.Contains(body, "2 to do") && !strings.Contains(body, "planten") {
		t.Errorf("second add: %s", body)
	}
	_, body = b.get(chores)
	if !strings.Contains(body, "2 to do") {
		t.Errorf("a tasks list speaks of doing: %s", body)
	}
	var ids []string
	for _, m := range regexp.MustCompile(`/check/([A-Za-z0-9]+)`).FindAllStringSubmatch(body, -1) {
		if len(ids) == 0 || ids[len(ids)-1] != m[1] {
			ids = append(ids, m[1])
		}
	}
	if len(ids) != 2 {
		t.Fatalf("two rows, got %d: %v", len(ids), ids)
	}
	res, body = b.htmx(chores+"/check/"+ids[0], csrf, nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "1 done") || !strings.Contains(body, "Clear") {
		t.Errorf("strike: %d %s", res.StatusCode, body)
	}
	res, body = b.htmx(chores+"/remove/"+ids[1], csrf, nil)
	if res.StatusCode != http.StatusOK || strings.Contains(body, "Not needed") {
		t.Errorf("not needed: %d %s", res.StatusCode, body)
	}
	res, body = b.htmx(chores+"/clear", csrf, nil)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Nothing to do") {
		t.Errorf("clear: %d %s", res.StatusCode, body)
	}
	// the polled fragment answers 304 to its own ETag
	res, _ = b.get(chores + "/rows")
	etag := res.Header.Get("ETag")
	res2, _ := b.do(http.MethodGet, chores+"/rows", nil, map[string]string{"If-None-Match": etag})
	if etag == "" || res2.StatusCode != http.StatusNotModified {
		t.Errorf("rows etag %q: %d", etag, res2.StatusCode)
	}
	// the member of the same household sees the shared list and not the personal one
	m, _ := signInByPhone(t, s, s.a.member)
	if res, _ := m.get(chores); res.StatusCode != http.StatusOK {
		t.Errorf("member opens the shared list: %d", res.StatusCode)
	}
	if res, _ := m.get(secret); res.StatusCode != http.StatusNotFound {
		t.Errorf("member opens the owner's personal list: %d", res.StatusCode)
	}
	if res, _ := m.htmx(secret+"/add", csrf, url.Values{"text": {"x"}}); res.StatusCode == http.StatusOK {
		t.Errorf("member adds to the owner's personal list: %d", res.StatusCode)
	}
	// sign out ends the session
	res, _ = b.form("/app/signout", url.Values{"_csrf": {csrf}})
	if res.StatusCode != http.StatusSeeOther {
		t.Errorf("sign out: %d", res.StatusCode)
	}
	if res, _ := b.get(lists); res.StatusCode != http.StatusSeeOther {
		t.Errorf("after sign out: %d", res.StatusCode)
	}
}

// fakeAuthenticator is a browser's passkey: one P-256 key that answers the
// two ceremonies the way a platform authenticator does, with no attestation.
type fakeAuthenticator struct {
	key    *ecdsa.PrivateKey
	credID []byte
	count  uint32
	rpID   string
	origin string
}

func newFakeAuthenticator(t *testing.T, origin string) *fakeAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(origin)
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &fakeAuthenticator{key: key, credID: id, rpID: u.Hostname(), origin: origin}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// cbor writes the little CBOR this needs: unsigned and negative ints, byte
// and text strings, and maps with a known number of pairs.
func cborHead(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 256:
		return []byte{major<<5 | 24, byte(n)}
	default:
		return []byte{major<<5 | 25, byte(n >> 8), byte(n)}
	}
}

func cborInt(i int64) []byte {
	if i >= 0 {
		return cborHead(0, uint64(i))
	}
	return cborHead(1, uint64(-1-i))
}

func cborBytes(b []byte) []byte { return append(cborHead(2, uint64(len(b))), b...) }
func cborText(s string) []byte  { return append(cborHead(3, uint64(len(s))), s...) }

func (f *fakeAuthenticator) coseKey() []byte {
	point, _ := f.key.PublicKey.Bytes() // 0x04, x, y
	x, y := point[1:33], point[33:65]
	var b bytes.Buffer
	b.Write(cborHead(5, 5))
	b.Write(cborInt(1))
	b.Write(cborInt(2)) // kty EC2
	b.Write(cborInt(3))
	b.Write(cborInt(-7)) // alg ES256
	b.Write(cborInt(-1))
	b.Write(cborInt(1)) // crv P-256
	b.Write(cborInt(-2))
	b.Write(cborBytes(x))
	b.Write(cborInt(-3))
	b.Write(cborBytes(y))
	return b.Bytes()
}

func (f *fakeAuthenticator) authData(flags byte, withKey bool) []byte {
	h := sha256.Sum256([]byte(f.rpID))
	var b bytes.Buffer
	b.Write(h[:])
	b.WriteByte(flags)
	f.count++
	_ = binary.Write(&b, binary.BigEndian, f.count)
	if withKey {
		b.Write(make([]byte, 16)) // aaguid
		_ = binary.Write(&b, binary.BigEndian, uint16(len(f.credID)))
		b.Write(f.credID)
		b.Write(f.coseKey())
	}
	return b.Bytes()
}

func (f *fakeAuthenticator) clientData(typ, challenge string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": f.origin})
	return raw
}

// create answers navigator.credentials.create for the options the server sent.
func (f *fakeAuthenticator) create(options []byte) []byte {
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	_ = json.Unmarshal(options, &opts)
	auth := f.authData(0x45, true) // UP, UV, AT
	var att bytes.Buffer
	att.Write(cborHead(5, 3))
	att.Write(cborText("fmt"))
	att.Write(cborText("none"))
	att.Write(cborText("attStmt"))
	att.Write(cborHead(5, 0))
	att.Write(cborText("authData"))
	att.Write(cborBytes(auth))
	raw, _ := json.Marshal(map[string]any{
		"id": b64(f.credID), "rawId": b64(f.credID), "type": "public-key",
		"response":               map[string]any{"clientDataJSON": b64(f.clientData("webauthn.create", opts.PublicKey.Challenge)), "attestationObject": b64(att.Bytes())},
		"clientExtensionResults": map[string]any{},
	})
	return raw
}

// get answers navigator.credentials.get, signing as the user handle says.
func (f *fakeAuthenticator) get(options []byte, userHandle string) []byte {
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	_ = json.Unmarshal(options, &opts)
	auth := f.authData(0x05, false) // UP, UV
	cd := f.clientData("webauthn.get", opts.PublicKey.Challenge)
	cdh := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), cdh[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, f.key, digest[:])
	raw, _ := json.Marshal(map[string]any{
		"id": b64(f.credID), "rawId": b64(f.credID), "type": "public-key",
		"response":               map[string]any{"clientDataJSON": b64(cd), "authenticatorData": b64(auth), "signature": b64(sig), "userHandle": b64([]byte(userHandle))},
		"clientExtensionResults": map[string]any{},
	})
	return raw
}

func TestWebClientPasskeyRegistersAndSignsIn(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	authn := newFakeAuthenticator(t, s.srv.URL)
	// the server's base URL is doma.test; the browser speaks to the test server by address,
	// so the authenticator answers for the origin the server was told
	authn.origin = "http://doma.test"
	authn.rpID = "doma.test"

	// register: begin, answer, finish
	res, options := b.get("/app/passkey/register/begin")
	if res.StatusCode != http.StatusOK || !strings.Contains(options, `"challenge"`) {
		t.Fatalf("register begin: %d %s", res.StatusCode, options)
	}
	res, body := b.do(http.MethodPost, "/app/passkey/register/finish", bytes.NewReader(authn.create([]byte(options))), map[string]string{"Content-Type": "application/json", "X-CSRF-Token": csrf, "User-Agent": "Mozilla/5.0 (Macintosh) Safari/605"})
	if res.StatusCode != http.StatusOK {
		t.Fatalf("register finish: %d %s", res.StatusCode, body)
	}
	// the passkey is one of the person's credentials now, named after the browser
	var me struct {
		Credentials []struct {
			Kind, Label, Platform string
		} `json:"credentials"`
	}
	if err := s.a.owner.Get(context.Background(), "/api/v1/me", &me); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range me.Credentials {
		if c.Kind == "passkey" {
			found = true
			if c.Label != "Safari on Mac" || c.Platform != "web" {
				t.Errorf("passkey credential: %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("no passkey among the credentials: %+v", me.Credentials)
	}
	// the offer is gone from the lists page
	if _, body := b.get("/app/h/" + s.a.id + "/lists"); strings.Contains(body, "Add a passkey") {
		t.Errorf("a browser with a passkey is still offered one")
	}
	// a fresh browser signs in with the passkey alone
	fresh := newBrowser(t, s.srv.URL)
	res, options = fresh.get("/app/passkey/login/begin")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login begin: %d %s", res.StatusCode, options)
	}
	res, body = fresh.do(http.MethodPost, "/app/passkey/login/finish", bytes.NewReader(authn.get([]byte(options), s.a.owner.PersonID)), map[string]string{"Content-Type": "application/json"})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `"/app"`) {
		t.Fatalf("login finish: %d %s", res.StatusCode, body)
	}
	if res, _ := fresh.get("/app"); res.StatusCode != http.StatusSeeOther || !strings.Contains(res.Header.Get("Location"), s.a.id) {
		t.Errorf("signed in by the passkey: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	// a replayed assertion with an old count, or a strange key, is refused
	res, options = fresh.get("/app/passkey/login/begin")
	stranger := newFakeAuthenticator(t, "http://doma.test")
	stranger.credID = authn.credID
	res, body = fresh.do(http.MethodPost, "/app/passkey/login/finish", bytes.NewReader(stranger.get([]byte(options), s.a.owner.PersonID)), map[string]string{"Content-Type": "application/json"})
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a stranger's key with the passkey's id: %d %s", res.StatusCode, body)
	}
	// a finish without a begin
	res, _ = fresh.do(http.MethodPost, "/app/passkey/login/finish", bytes.NewReader(authn.get([]byte(options), s.a.owner.PersonID)), map[string]string{"Content-Type": "application/json"})
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("finish without a ceremony: %d", res.StatusCode)
	}
}

func TestWebClientHomesTripsAndFamily(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	base := "/app/h/" + s.a.id
	// homes: the first home is there; a second one is made
	res, body := b.get(base + "/homes")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Home") {
		t.Fatalf("homes: %d", res.StatusCode)
	}
	res, _ = b.form(base+"/homes", url.Values{"_csrf": {csrf}, "name": {"Hut"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("create home: %d", res.StatusCode)
	}
	hut := res.Header.Get("Location")
	hutID := hut[strings.LastIndex(hut, "/")+1:]
	// a staple at the hut, flagged out: the home page says so and the default list gets it
	res, _ = b.form(hut+"/staples", url.Values{"_csrf": {csrf}, "text": {"melk"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("add staple: %d", res.StatusCode)
	}
	_, body = b.get(hut)
	ids := regexp.MustCompile(`/flag/([A-Za-z0-9]+)`).FindStringSubmatch(body)
	if ids == nil || !strings.Contains(body, "melk") {
		t.Fatalf("the staple is not on the home page: %s", body)
	}
	melk := ids[1]
	if res, _ := b.form(hut+"/flag/"+melk, url.Values{"_csrf": {csrf}, "state": {"out"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("flag out: %d", res.StatusCode)
	}
	_, body = b.get(hut)
	if !strings.Contains(body, `dm-flag-out`) || !strings.Contains(body, "1 out") && !strings.Contains(body, ">out<") {
		t.Errorf("the flag does not read out: %s", body)
	}
	if _, body := b.get(base + "/l/" + s.a.list); !strings.Contains(body, "melk") {
		t.Errorf("out did not put melk on the default list")
	}
	// a trip from Home to the hut: melk is to buy, since Home has no flag for it; Arrived closes it
	res, body = b.get(base + "/trips")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Plan a trip") {
		t.Fatalf("trips: %d %s", res.StatusCode, body)
	}
	res, _ = b.form(base+"/trips", url.Values{"_csrf": {csrf}, "from": {s.a.home}, "to": {hutID}, "date": {"2026-11-08"}, "list": {s.a.list}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("plan: %d", res.StatusCode)
	}
	trip := res.Header.Get("Location")
	_, body = b.get(trip)
	if !strings.Contains(body, "Buy") || !strings.Contains(body, "melk") || !strings.Contains(body, "on the list") {
		t.Errorf("the plan lacks melk to buy, on the list already: %s", body)
	}
	if res, _ := b.form(base+"/trips", url.Values{"_csrf": {csrf}, "from": {s.a.home}, "to": {s.a.home}, "date": {"2026-11-08"}}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a trip to the same home: %d", res.StatusCode)
	}
	if res, _ := b.form(trip+"/arrived", url.Values{"_csrf": {csrf}}); res.StatusCode != http.StatusSeeOther {
		t.Errorf("arrived: %d", res.StatusCode)
	}
	if _, body := b.get(base + "/trips"); !strings.Contains(body, "Past") || !strings.Contains(body, "arrived") {
		t.Errorf("the trip is not among the past ones: %s", body)
	}
	if res, _ := b.form(trip+"/arrived", url.Values{"_csrf": {csrf}}); res.StatusCode != http.StatusConflict {
		t.Errorf("arriving twice: %d", res.StatusCode)
	}
	// sections: the phone puts melk under Fridge and adds zout under none; the page shows
	// zout first and melk under the header
	{
		clock, _ := domain.NewClock("m", nil)
		zout := domain.NewID()
		var resp service.SyncResponse
		err := s.a.member.Sync(context.Background(), service.SyncRequest{Households: []service.SyncHousehold{{ID: s.a.id, Events: []json.RawMessage{
			event(clock, "item.named", map[string]any{"item_id": zout, "name": "zout"}),
			event(clock, "staple.added", map[string]any{"home_id": hutID, "item_id": zout, "sort": 9000}),
			event(clock, "staple.added", map[string]any{"home_id": hutID, "item_id": melk, "sort": 1000, "section": "Fridge"}),
		}}}}, &resp)
		if err != nil || len(resp.Households[0].Accepted) != 3 {
			t.Fatalf("sections: %v %+v", err, resp)
		}
		_, body := b.get(hut)
		z, h, m := strings.Index(body, "zout"), strings.Index(body, "<h3>Fridge</h3>"), strings.LastIndex(body, "melk")
		if z < 0 || h < z || m < h {
			t.Errorf("the staples are not under their sections: zout %d, Fridge %d, melk %d", z, h, m)
		}
	}
	// family: members, an invite with its QR, a guest link, the devices
	res, body = b.get(base + "/family")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "Family A owner") || !strings.Contains(body, "Family A member") || !strings.Contains(body, "Your devices") {
		t.Fatalf("family: %d %s", res.StatusCode, body)
	}
	res, body = b.form(base+"/family/invite", url.Values{"_csrf": {csrf}, "role": {"member"}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "/i/") || !strings.Contains(body, "<svg") {
		t.Errorf("invite: %d %s", res.StatusCode, body)
	}
	res, body = b.form(base+"/family/guests", url.Values{"_csrf": {csrf}, "label": {"cleaner web"}, "home": {s.a.home}, "list": {s.a.list}, "days": {"7"}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "/g/") {
		t.Errorf("guest link: %d %s", res.StatusCode, body)
	}
	_, body = b.get(base + "/family")
	if !strings.Contains(body, "cleaner web") || !strings.Contains(body, "member invite") {
		t.Errorf("the family page lacks the new link or invite: %s", body)
	}
	// a member sees no invite form and may not invite
	m, mcsrf := signInByPhone(t, s, s.a.member)
	if _, body := m.get(base + "/family"); strings.Contains(body, "Make a link") || strings.Contains(body, `name="role"`) {
		t.Errorf("a member is offered the owner's forms")
	}
	if res, _ := m.form(base+"/family/invite", url.Values{"_csrf": {mcsrf}, "role": {"member"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("a member invites: %d", res.StatusCode)
	}
	// the other household's pages are 404 here too
	for _, p := range []string{"/homes", "/trips", "/family"} {
		if res, _ := b.get("/app/h/" + s.b.id + p); res.StatusCode != http.StatusNotFound {
			t.Errorf("household B %s: %d", p, res.StatusCode)
		}
	}
}

// A camera that read the browser's code lands on a page with a button that
// hands the code to doma on the phone.
// The list page at a computer: the catalog's matches while typing, a row edited
// as the line it was typed as, Recent beside the list, and the stream that
// says the household changed.
func TestWebClientListSuggestsEditsAndHears(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	list := "/app/h/" + s.a.id + "/l/" + s.a.list
	for _, line := range []string{"melk 2", "brood", "boter"} {
		if res, _ := b.htmx(list+"/add", csrf, url.Values{"text": {line}}); res.StatusCode != http.StatusOK {
			t.Fatalf("add %s: %d", line, res.StatusCode)
		}
	}
	// matches: a word that starts with what is typed, nothing for nothing typed
	if _, body := b.get(list + "/suggest?text=b"); !strings.Contains(body, ">boter<") || !strings.Contains(body, ">brood<") || strings.Contains(body, ">melk<") {
		t.Errorf("matches for b: %s", body)
	}
	if _, body := b.get(list + "/suggest?text="); strings.TrimSpace(body) != "" {
		t.Errorf("matches for nothing: %q", body)
	}
	if res, _ := b.get("/app/h/" + s.b.id + "/l/" + s.b.list + "/suggest?text=b"); res.StatusCode != http.StatusNotFound {
		t.Errorf("another household's matches: %d, want 404", res.StatusCode)
	}
	// a row as a field holds its line; saved, the quantity, unit and note are the entry's
	_, body := b.get(list + "/rows")
	m := regexp.MustCompile(`/edit/([A-Za-z0-9]+)`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no Edit on the rows: %s", body)
	}
	if _, form := b.get(list + "/edit/" + m[1]); !strings.Contains(form, `value="melk 2"`) {
		t.Errorf("the edit field: %s", form)
	}
	res, body := b.htmx(list+"/edit/"+m[1], csrf, url.Values{"text": {"volle melk 1,5 l (de blauwe)"}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "volle melk") || !strings.Contains(body, "1.5 l") || !strings.Contains(body, "de blauwe") {
		t.Errorf("after the edit: %d %s", res.StatusCode, body)
	}
	if !strings.Contains(body, `id="side-lists" hx-swap-oob="true"`) || !strings.Contains(body, `id="count" role="status" hx-swap-oob="true"`) {
		t.Errorf("the rows do not carry the sidebar and the count: %s", body)
	}
	// struck and cleared, the item is under Recent, and a tap there puts it back
	b.htmx(list+"/check/"+m[1], csrf, url.Values{})
	b.htmx(list+"/clear", csrf, url.Values{})
	_, page := b.get(list)
	_, recent, found := strings.Cut(page, `id="recent"`)
	if !found {
		t.Fatalf("no Recent on the page: %s", page)
	}
	if !strings.Contains(recent, "Add volle melk again") {
		t.Errorf("Recent is without the cleared item: %s", recent)
	}
	// the stream: one "changed" when the household changes, here by another member
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.srv.URL+"/app/h/"+s.a.id+"/events", nil)
	stream, err := b.c.Do(req)
	if err != nil || stream.StatusCode != http.StatusOK || stream.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("the stream: %v %v", err, stream)
	}
	defer func() { _ = stream.Body.Close() }()
	other, otherCSRF := signInByPhone(t, s, s.a.member)
	other.htmx(list+"/add", otherCSRF, url.Values{"text": {"kaas"}})
	heard := false
	lines := bufio.NewScanner(stream.Body)
	for lines.Scan() {
		if lines.Text() == "event: changed" {
			heard = true
			break
		}
	}
	if !heard {
		t.Errorf("the stream said nothing after another member's add: %v", lines.Err())
	}
	if res, _ := b.get("/app/h/" + s.b.id + "/events"); res.StatusCode != http.StatusNotFound {
		t.Errorf("another household's stream: %d, want 404", res.StatusCode)
	}
}

// What a member manages from a browser: a list's name and colour, sharing and
// archiving it, a home's name, a spot's, and the sections of its staples.
func TestWebClientManagesListsHomesAndSections(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	base := "/app/h/" + s.a.id
	list := base + "/l/" + s.a.list
	post := func(path string, v url.Values) reply {
		v.Set("_csrf", csrf)
		res, _ := b.form(path, v)
		return res
	}
	// a list: renamed and recoloured; the first list does not archive
	if res := post(list+"/rename", url.Values{"name": {"Boodschappen"}, "colour": {"list-3"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("rename: %d", res.StatusCode)
	}
	if _, body := b.get(list); !strings.Contains(body, "<h1>Boodschappen</h1>") || !strings.Contains(body, "dm-dot-list-3") {
		t.Errorf("the list after its rename: %s", body)
	}
	if res := post(list+"/archive", url.Values{}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("archiving the first list: %d, want 422", res.StatusCode)
	}
	if res := post("/app/h/"+s.b.id+"/l/"+s.b.list+"/rename", url.Values{"name": {"x"}}); res.StatusCode != http.StatusNotFound {
		t.Errorf("renaming another household's list: %d, want 404", res.StatusCode)
	}
	// a personal list shared: a household list with what was open, the personal one gone
	mine := post(base+"/lists", url.Values{"name": {"Cadeaus"}, "who": {"me"}, "what": {"shopping"}}).Header.Get("Location")
	post(mine+"/add", url.Values{"text": {"boek"}})
	shared := post(mine+"/share", url.Values{}).Header.Get("Location")
	if shared == "" || shared == mine {
		t.Fatalf("share went to %q", shared)
	}
	if _, body := b.get(shared); !strings.Contains(body, "<h1>Cadeaus</h1>") || !strings.Contains(body, "boek") {
		t.Errorf("the shared list: %s", body)
	}
	if res, _ := b.get(mine); res.StatusCode != http.StatusNotFound {
		t.Errorf("the personal list after sharing: %d, want 404", res.StatusCode)
	}
	other, _ := signInByPhone(t, s, s.a.member)
	if res, _ := other.get(shared); res.StatusCode != http.StatusOK {
		t.Errorf("another member opening the shared list: %d", res.StatusCode)
	}
	// archive asks once more on the page, then the list is gone
	if _, body := b.get(shared + "?arm=archive"); !strings.Contains(body, "Really archive?") {
		t.Errorf("no second word for archive: %s", body)
	}
	if res := post(shared+"/archive", url.Values{}); res.StatusCode != http.StatusSeeOther || !strings.HasSuffix(res.Header.Get("Location"), "/lists") {
		t.Errorf("archive: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := b.get(shared); res.StatusCode != http.StatusNotFound {
		t.Errorf("the archived list: %d, want 404", res.StatusCode)
	}
	// a home: renamed; staples moved under a section, added to it, the section renamed and dissolved
	home := base + "/home/" + s.a.home
	post(home+"/rename", url.Values{"name": {"Gouda"}})
	post(home+"/staples", url.Values{"text": {"melk"}})
	post(home+"/staples", url.Values{"text": {"zout"}})
	_, body := b.get(home)
	if !strings.Contains(body, "<h1>Gouda</h1>") {
		t.Errorf("the home after its rename: %s", body)
	}
	m := regexp.MustCompile(`\?move=([A-Za-z0-9]+)#s-[A-Za-z0-9]+" aria-label="Move melk`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no Move on melk: %s", body)
	}
	if _, body := b.get(home + "?move=" + m[1]); !strings.Contains(body, `placeholder="New section"`) {
		t.Errorf("the move row: %s", body)
	}
	post(home+"/staples/"+m[1]+"/move", url.Values{"section": {" Koelkast "}})
	post(home+"/staples", url.Values{"text": {"kaas"}, "section": {"koelkast"}})
	_, body = b.get(home)
	_, fridge, found := strings.Cut(body, "<h3>Koelkast</h3>")
	if !found || !strings.Contains(fridge, "melk") || !strings.Contains(fridge, "kaas") || strings.Contains(fridge, "zout") {
		t.Errorf("the section: %s", body)
	}
	post(home+"/section", url.Values{"old": {"Koelkast"}, "name": {"Fridge"}})
	if _, body := b.get(home); !strings.Contains(body, "<h3>Fridge</h3>") || strings.Contains(body, "<h3>Koelkast</h3>") {
		t.Errorf("the section after its rename: %s", body)
	}
	post(home+"/section", url.Values{"old": {"Fridge"}, "name": {""}})
	if _, body := b.get(home); strings.Contains(body, "<h3>") || !strings.Contains(body, "kaas") {
		t.Errorf("the dissolved section kept its header or lost its staples: %s", body)
	}
	if res := post(home+"/staples/"+m[1]+"/move", url.Values{"section": {strings.Repeat("x", 41)}}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a section name too long: %d, want 422", res.StatusCode)
	}
	// a spot, made on the phone: renamed, then removed after the second word
	clock, _ := domain.NewClock("m", nil)
	spot := domain.NewID()
	var resp service.SyncResponse
	if err := s.a.owner.Sync(context.Background(), service.SyncRequest{Households: []service.SyncHousehold{{ID: s.a.id, Events: []json.RawMessage{
		event(clock, "spot.created", map[string]any{"spot_id": spot, "home_id": s.a.home, "name": "Kast"}),
	}}}}, &resp); err != nil {
		t.Fatal(err)
	}
	post(home+"/spots/"+spot+"/rename", url.Values{"name": {"Voorraadkast"}})
	if _, body := b.get(home + "?arm=" + spot); !strings.Contains(body, "Voorraadkast") || !strings.Contains(body, "Really remove?") {
		t.Errorf("the spot renamed and armed: %s", body)
	}
	post(home+"/spots/"+spot+"/remove", url.Values{})
	if _, body := b.get(home); strings.Contains(body, "Voorraadkast") {
		t.Errorf("the removed spot is still there")
	}
	if res := post(base+"/home/"+s.b.home+"/spots/"+spot+"/rename", url.Values{"name": {"x"}}); res.StatusCode != http.StatusNotFound {
		t.Errorf("a spot through another home: %d, want 404", res.StatusCode)
	}
}

// History and All items in a browser: the month's purchases, never another
// person's own list's, and the three ways to tidy an item.
func TestWebClientHistoryAndItems(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	base := "/app/h/" + s.a.id
	list := base + "/l/" + s.a.list
	post := func(br *browser, token, path string, v url.Values) reply {
		v.Set("_csrf", token)
		res, _ := br.form(path, v)
		return res
	}
	buy := func(br *browser, token, list string, lines ...string) {
		for _, line := range lines {
			post(br, token, list+"/add", url.Values{"text": {line}})
		}
		_, body := br.get(list)
		for _, m := range regexp.MustCompile(`/check/([A-Za-z0-9]+)" hx-post`).FindAllStringSubmatch(body, -1) {
			post(br, token, list+"/check/"+m[1], url.Values{})
		}
		post(br, token, list+"/clear", url.Values{})
	}
	// two shops: a merge replays both names as one item, and two of it open at once are one entry
	buy(b, csrf, list, "melk 2")
	buy(b, csrf, list, "mlek")
	post(b, csrf, list+"/add", url.Values{"text": {"brood"}})
	// another member's own list is theirs: its purchases are not in the owner's month
	other, otherCSRF := signInByPhone(t, s, s.a.member)
	own := post(other, otherCSRF, base+"/lists", url.Values{"name": {"Mijn"}, "who": {"me"}, "what": {"shopping"}}).Header.Get("Location")
	buy(other, otherCSRF, own, "geheim")

	res, body := b.get(base + "/history")
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "2 bought") || !strings.Contains(body, ">melk<") || !strings.Contains(body, "2x") || !strings.Contains(body, ">mlek<") {
		t.Fatalf("the month: %d %s", res.StatusCode, body)
	}
	if strings.Contains(body, "geheim") || strings.Contains(body, "brood") {
		t.Errorf("the month shows another person's purchase or an open entry: %s", body)
	}
	if _, body := other.get(base + "/history"); !strings.Contains(body, "geheim") || !strings.Contains(body, "3 bought") {
		t.Errorf("the member's own month: %s", body)
	}
	if _, body := b.get(base + "/history?month=2020-01"); !strings.Contains(body, "January 2020") || !strings.Contains(body, "Nothing bought this month.") || !strings.Contains(body, "month=2020-02") {
		t.Errorf("an empty month: %s", body)
	}
	// All items has the never bought brood; the search narrows it
	_, body = b.get(base + "/items")
	if !strings.Contains(body, ">brood<") || !strings.Contains(body, ">melk<") {
		t.Errorf("all items: %s", body)
	}
	id := func(name string) string {
		_, body := b.get(base + "/items")
		m := regexp.MustCompile(`rename=([A-Za-z0-9]+)" aria-label="Rename ` + name + `"`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("%s is not among the items", name)
		}
		return m[1]
	}
	if _, body := b.get(base + "/items?q=ml"); !strings.Contains(body, ">mlek<") || strings.Contains(body, ">melk<") {
		t.Errorf("the search: %s", body)
	}
	// merge the typo into the item to keep: one item, both purchases
	mlek := id("mlek")
	if _, body := b.get(base + "/items?merge=" + mlek); !strings.Contains(body, `<option value="melk">`) || strings.Contains(body, `<option value="mlek">`) {
		t.Errorf("the merge field: %s", body)
	}
	if res := post(b, csrf, base+"/items/"+mlek+"/merge", url.Values{"into": {"nergens"}}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("merging into no item: %d, want 422", res.StatusCode)
	}
	if res := post(b, csrf, base+"/items/"+mlek+"/merge", url.Values{"into": {"Melk"}, "q": {"ml"}}); res.StatusCode != http.StatusSeeOther || !strings.HasSuffix(res.Header.Get("Location"), "/items?q=ml") {
		t.Errorf("merge: %d to %q", res.StatusCode, res.Header.Get("Location"))
	}
	if _, body := b.get(base + "/history"); strings.Contains(body, ">mlek<") || !strings.Contains(body, "2 times") || !strings.Contains(body, "3x") {
		t.Errorf("the month after the merge: %s", body)
	}
	// rename, then retire after the second word
	brood := id("brood")
	post(b, csrf, base+"/items/"+brood+"/rename", url.Values{"name": {"volkorenbrood"}})
	if _, body := b.get(list); !strings.Contains(body, "volkorenbrood") {
		t.Errorf("the list after the rename: %s", body)
	}
	if _, body := b.get(base + "/items?arm=" + brood); !strings.Contains(body, "Really retire?") {
		t.Errorf("no second word for retire: %s", body)
	}
	post(b, csrf, base+"/items/"+brood+"/retire", url.Values{})
	if _, body := b.get(base + "/items"); strings.Contains(body, "volkorenbrood") {
		t.Errorf("the retired item is still among the items")
	}
	if res := post(b, csrf, "/app/h/"+s.b.id+"/items/"+brood+"/retire", url.Values{}); res.StatusCode != http.StatusNotFound {
		t.Errorf("an item through another household: %d, want 404", res.StatusCode)
	}
}

// The family's pages speak the browser's language: Dutch and Slovak beside
// English, the rows and what the service refuses included.
func TestWebClientSpeaksTheBrowsersLanguage(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	list := "/app/h/" + s.a.id + "/l/" + s.a.list
	b.htmx(list+"/add", csrf, url.Values{"text": {"melk"}})
	in := func(lang, path string) string {
		_, body := b.do(http.MethodGet, path, nil, map[string]string{"Accept-Language": lang})
		return body
	}
	if body := in("nl-NL,nl;q=0.9,en;q=0.8", list); !strings.Contains(body, `<html lang="nl">`) || !strings.Contains(body, "Lijsten") || !strings.Contains(body, "1 te halen") || !strings.Contains(body, "Niet nodig") {
		t.Errorf("the list in Dutch: %s", body)
	}
	if body := in("sk", list+"/rows"); !strings.Contains(body, "Netreba") || strings.Contains(body, "Not needed") {
		t.Errorf("the rows in Slovak: %s", body)
	}
	if body := in("de,fr", list); !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, "1 to get") {
		t.Errorf("a language doma does not speak is not English: %s", body)
	}
	// what the service refuses is said in the language too
	res, body := b.do(http.MethodPost, list+"/rename", strings.NewReader(url.Values{"_csrf": {csrf}, "name": {""}}.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Accept-Language": "nl"})
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "geef de lijst een naam") {
		t.Errorf("a refused rename in Dutch: %d %s", res.StatusCode, body)
	}
	// the sign-in page, before anyone is known
	fresh := newBrowser(t, s.srv.URL)
	if _, body := fresh.do(http.MethodGet, "/app", nil, map[string]string{"Accept-Language": "sk"}); !strings.Contains(body, "Prihlásenie") {
		t.Errorf("the sign-in page in Slovak: %s", body)
	}
}

// A page links its sheet and scripts by their content's hash, so a new build
// is never drawn with an hour-old sheet; such an address is kept for good.
func TestStaticFilesAreLinkedByTheirHash(t *testing.T) {
	s := newSuite(t)
	b := newBrowser(t, s.srv.URL)
	_, body := b.get("/app")
	m := regexp.MustCompile(`href="(/static/doma\.css\?v=[0-9a-f]{12})"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("the sign-in page links no hashed sheet: %s", body)
	}
	if res, _ := b.get(m[1]); res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("the hashed sheet: %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	if res, _ := b.get("/static/doma.css"); strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("the bare address is kept for good: %q", res.Header.Get("Cache-Control"))
	}
}

func TestVouchPageOpensTheApp(t *testing.T) {
	s := newSuite(t)
	b := newBrowser(t, s.srv.URL)
	_, body := b.get("/app")
	m := vouchLink.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no code on the sign-in page: %s", body)
	}
	// the host is base_url's, which is what the phone knows the doma by
	res, page := b.get("/app/v/" + m[1])
	want := `href="doma://vouch/doma.test#` + m[1] + `"`
	if res.StatusCode != http.StatusOK || !strings.Contains(page, want) || !strings.Contains(page, "Open in doma") {
		t.Fatalf("vouch page %d lacks %s: %s", res.StatusCode, want, page)
	}
}

// A browser signed in by a phone is that phone's: when the phone is removed,
// the browser is signed out with it.
func TestABrowserGoesWithTheKeyThatSignedItIn(t *testing.T) {
	s := newSuite(t)
	b, _ := signInByPhone(t, s, s.a.member)
	lists := "/app/h/" + s.a.id + "/lists"
	if res, _ := b.get(lists); res.StatusCode != http.StatusOK {
		t.Fatalf("signed in: %d", res.StatusCode)
	}
	if err := s.a.owner.Do(context.Background(), http.MethodDelete, "/api/v1/credentials/"+s.a.member.CredentialID, nil, nil); err != nil {
		t.Fatalf("the owner removes the member's phone: %v", err)
	}
	if res, _ := b.get(lists); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/app" {
		t.Errorf("after the phone was removed: %d to %q, want the sign-in page", res.StatusCode, res.Header.Get("Location"))
	}
}

// What the review of 2026-12-26 asked of the pages: a second word before
// anything that cannot be taken back, a refusal that keeps what was typed,
// a page that goes to the sign-in when its session is gone, and days in the
// household's own time.
func TestWebClientAsksTwiceAndKeepsWhatWasTyped(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	base := "/app/h/" + s.a.id
	list := base + "/l/" + s.a.list
	post := func(path string, v url.Values) reply {
		v.Set("_csrf", csrf)
		res, _ := b.form(path, v)
		return res
	}
	// no line of the page's own style: the sprite is hidden by the sheet
	_, body := b.get(list)
	if strings.Contains(body, `style="`) {
		t.Errorf("the page carries a style attribute, which its CSP refuses")
	}
	if !strings.Contains(body, `class="dm-skip"`) || !strings.Contains(body, `id="main"`) {
		t.Errorf("no way past the sidebar for the keyboard")
	}
	// Clear asks once more, in the rows and in the page
	post(list+"/add", url.Values{"text": {"melk"}})
	_, body = b.get(list)
	m := regexp.MustCompile(`/check/([A-Za-z0-9]+)`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no row: %s", body)
	}
	post(list+"/check/"+m[1], url.Values{})
	if _, body := b.get(list); !strings.Contains(body, `?arm=clear`) || strings.Contains(body, "Really clear?") || strings.Contains(body, "hx-confirm") {
		t.Errorf("Clear at rest: %s", body)
	}
	if _, body := b.get(list + "/rows?arm=clear"); !strings.Contains(body, "Really clear?") || !strings.Contains(body, "Keep it") {
		t.Errorf("Clear armed: %s", body)
	}
	// an add that is refused comes back with its reason and what was typed
	long := strings.Repeat("x", 250)
	res, body := b.htmx(list+"/add", csrf, url.Values{"text": {long}})
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `role="alert"`) || !strings.Contains(body, `value="`+long+`"`) {
		t.Errorf("a refused add: %d %s", res.StatusCode, body)
	}
	// the family page: a second word before a member, a link or a device goes
	_, body = b.get(base + "/family")
	if strings.Contains(body, "/remove\"><input") || !strings.Contains(body, "?arm=member:") || !strings.Contains(body, "?arm=device:") {
		t.Errorf("the family page removes at one word: %s", body)
	}
	if !strings.Contains(body, "Sign this browser out") || strings.Contains(body, "this browser</span>") {
		t.Errorf("a browser signed in by a phone calls the phone itself: %s", body)
	}
	arm := regexp.MustCompile(`\?arm=(member:[A-Za-z0-9]+)`).FindStringSubmatch(body)
	if _, body := b.get(base + "/family?arm=" + arm[1]); !strings.Contains(body, "Really remove?") || !strings.Contains(body, "Keep it") {
		t.Errorf("the member armed: %s", body)
	}
	// a fragment asked for with no session sends the page to the sign-in
	gone := newBrowser(t, s.srv.URL)
	res, body = gone.do(http.MethodGet, list+"/rows", nil, map[string]string{"HX-Request": "true"})
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("HX-Redirect") != "/app" || strings.Contains(body, "<html") {
		t.Errorf("a fragment without a session: %d %q %s", res.StatusCode, res.Header.Get("HX-Redirect"), body)
	}
	if res, _ := gone.get(base + "/events"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the stream without a session: %d", res.StatusCode)
	}
	// something that is not there is said in a page of doma's, not a bare line
	if res, body := b.get(base + "/l/nothing"); res.StatusCode != http.StatusNotFound || !strings.Contains(body, "Back to the lists") {
		t.Errorf("a list that is not there: %d %s", res.StatusCode, body)
	}
	// a trip planned on a phone at its own midnight (23:00 the evening before, in UTC)
	// is written as the day it is at home
	var hut string
	if loc := post(base+"/homes", url.Values{"name": {"Hut"}}).Header.Get("Location"); loc != "" {
		hut = loc[strings.LastIndex(loc, "/")+1:]
	}
	amsterdam, _ := time.LoadLocation("Europe/Amsterdam")
	day := time.Date(2027, 1, 15, 0, 0, 0, 0, amsterdam)
	clock, _ := domain.NewClock("p", nil)
	trip := domain.NewID()
	if err := s.a.owner.Sync(context.Background(), service.SyncRequest{Households: []service.SyncHousehold{{ID: s.a.id, Events: []json.RawMessage{
		event(clock, "trip.planned", map[string]any{"trip_id": trip, "from_home_id": s.a.home, "to_home_id": hut, "date": day.UnixMilli()}),
	}}}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, body := b.get(base + "/trip/" + trip); !strings.Contains(body, "15 Jan 2027") {
		t.Errorf("the trip's day: %s", body)
	}
	if _, body := b.get(base + "/trip/" + trip + "?arm=cancel"); !strings.Contains(body, "Really cancel?") {
		t.Errorf("Cancel armed: %s", body)
	}
}

// A form that is refused comes back holding what it was given.
func TestARefusedFormKeepsWhatItWasGiven(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	base := "/app/h/" + s.a.id
	long := strings.Repeat("n", 201)
	res, body := b.form(base+"/lists", url.Values{"_csrf": {csrf}, "name": {long}, "who": {"me"}, "what": {"tasks"}})
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, `value="`+long+`"`) {
		t.Fatalf("a list name too long: %d", res.StatusCode)
	}
	if !strings.Contains(body, `value="me" checked`) || !strings.Contains(body, `value="tasks" checked`) {
		t.Errorf("the choices were reset: %s", body)
	}
	res, body = b.form(base+"/homes", url.Values{"_csrf": {csrf}, "name": {long}})
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, `value="`+long+`"`) {
		t.Errorf("a home name too long: %d", res.StatusCode)
	}
}

// A flag nobody has looked at for longer than the household's staleness
// reads as unknown on the home's page, and as it was set before that.
func TestAFlagFadesToUnknown(t *testing.T) {
	s := newSuite(t)
	b, csrf := signInByPhone(t, s, s.a.owner)
	home := "/app/h/" + s.a.id + "/home/" + s.a.home
	post := func(path string, v url.Values) {
		v.Set("_csrf", csrf)
		b.form(path, v)
	}
	post(home+"/staples", url.Values{"text": {"zout"}})
	_, body := b.get(home)
	m := regexp.MustCompile(`/flag/([A-Za-z0-9]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no flag control: %s", body)
	}
	post(home+"/flag/"+m[1], url.Values{"state": {"have"}})
	if _, body := b.get(home); !strings.Contains(body, `dm-flag dm-flag-have`) {
		t.Fatalf("the flag just set: %s", body)
	}
	s.svc.SetClock(func() time.Time { return time.Now().Add(61 * 24 * time.Hour) })
	if _, body := b.get(home); !strings.Contains(body, `dm-flag dm-flag-unknown`) || strings.Contains(body, `dm-flag dm-flag-have`) {
		t.Errorf("sixty-one days on the flag still reads as set: %s", body)
	}
}
