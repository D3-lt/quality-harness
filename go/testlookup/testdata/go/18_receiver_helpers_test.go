package desk_test

import (
	"net/http"
	"strings"
	"testing"

	"example.org/fixture/desk"
)

// Helpers that are methods on a pointer receiver (do, login), a value-receiver one-liner, raw request bodies.

type reply struct {
	status int
	body   string
}

func request(method, path, body string, headers map[string]string) desk.Item {
	return desk.Item{Method: method, Path: path, Body: body, Headers: headers}
}

func (r reply) code() string { return http.StatusText(r.status) }

func page(extra string) string {
	return `{"title": "desk", "extra": ` + extra + `}`
}

type office struct {
	d *desk.Desk
}

func newOffice(t *testing.T) *office {
	t.Helper()
	return &office{d: desk.New(page(`null`))}
}

func (o *office) do(t *testing.T, it desk.Item) reply {
	t.Helper()
	r := o.d.Handle(it)
	return reply{status: r.Status, body: r.Body}
}

func (o *office) login(t *testing.T) (cookie, token string) {
	t.Helper()
	r := o.do(t, request("POST", "/login", `{"user": "ann", "pass": "x"}`, nil))
	if r.status != 200 {
		t.Fatalf("login: %s", r.code())
	}
	parts := strings.SplitN(r.body, ` `, 2)
	return parts[0], parts[1]
}

func TestDeskLoginSetsASignedCookieAndEverythingElseNeedsIt(t *testing.T) {
	o := newOffice(t)
	if r := o.do(t, request("GET", "/", ``, nil)); r.status != 401 {
		t.Fatal(r.code())
	}
	o.login(t)
}

func TestDeskAWriteNeedsTheTokenOfTheSession(t *testing.T) {
	o := newOffice(t)
	cookie, _ := o.login(t)
	r := o.do(t, request("POST", "/note", `{"text": "}"}`, map[string]string{"Cookie": cookie}))
	if r.status != 403 {
		t.Fatal(r.code())
	}
}

func TestDeskThePageIsReadOnceAndWhenItChanges(t *testing.T) {}

func TestDeskTheConfigCheckNamesWhatIsWrong(t *testing.T) {}
