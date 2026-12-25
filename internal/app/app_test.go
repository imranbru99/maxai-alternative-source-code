package app

import (
	"context"
	"fmt"
	"io/fs"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/agent"
	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

func TestDecimals(t *testing.T) {
	for s, want := range map[string]int64{"0": 0, "0.15": 150000, ".5": 500000, "3": 3000000, "2.": 2000000, "0.000001": 1, "1.1000000000": 1100000, "999999999": 999999999000000} {
		if n, err := parseDec(s, 6); err != nil || n != want {
			t.Errorf("%q: %d %v", s, n, err)
		}
	}
	for _, s := range []string{"", ".", "-1", "+1", "1,5", "1e3", "0x1", "1 000", "0.0000001", "1.2.3", "NaN", "٣", "9999999999"} {
		if n, err := parseDec(s, 6); err == nil {
			t.Errorf("%q was read as %d", s, n)
		}
	}
	for n, want := range map[int64]string{0: "0.00", 1: "0.000000001", 1500000000: "1.50", -2000000000: "-2.00", 123456789: "0.123456789"} {
		if s := dec(n, 9, 2); s != want {
			t.Errorf("%d: %s", n, s)
		}
	}
	for n, want := range map[int64]string{0: "0.00 X", 999: "under 0.000001 X", 56000: "0.000056 X", 1300000: "0.0013 X", 999999999: "1.00 X", 1234567890123: "1,234.57 X", 1005000000: "1.01 X", 1004999999: "1.00 X"} {
		if s := amount(n, "X"); s != want {
			t.Errorf("%d: %s, not %s", n, s, want)
		}
	}
}

func TestCostIsExact(t *testing.T) {
	// one token at 0.15 for a million is 0.00000015, which is 150 billionths
	if own, book := costOf(1, 0, 150000, 0, 1000000); own != 150 || book != 150 {
		t.Error(own, book)
	}
	// 1 token at 0.0005 for a million is half a billionth: rounded up once
	if own, book := costOf(1, 0, 500, 0, 1000000); own != 1 || book != 1 {
		t.Error(own, book)
	}
	// the exchange is worked out from the exact value and not from the rounded one
	if own, book := costOf(1, 0, 500, 0, 2000000); own != 1 || book != 1 {
		t.Error(own, book)
	}
	if _, book := costOf(100_000_000, 100_000_000, 1_000_000_000_000, 1_000_000_000_000, 1_000_000_000_000); book <= 0 {
		t.Error("overflow", book)
	}
	for i := int64(1); i < 3000; i += 7 {
		in, out, pi, po, rate := i*31, i*17, i*977, i*3331, i*1009
		own, book := costOf(in, out, pi, po, rate)
		exact := new(big.Rat).SetFrac(big.NewInt(in*pi+out*po), big.NewInt(1000))
		ceil := func(r *big.Rat) int64 {
			q, m := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
			if m.Sign() > 0 {
				q.Add(q, big.NewInt(1))
			}
			return q.Int64()
		}
		if own != ceil(exact) || book != ceil(new(big.Rat).Mul(exact, big.NewRat(rate, 1000000))) {
			t.Fatal(i, own, book)
		}
	}
}

func TestFind(t *testing.T) {
	for _, x := range []struct {
		text               string
		email, phone, card int
	}{
		{"Write to ana.b@example.co.uk or bo@x.org.", 2, 0, 0}, {"mail me at ana@localhost", 0, 0, 0}, {"Jörg: jörg@bücher.example", 1, 0, 0},
		{"Call +880 1711-123456 or 01711 123456", 0, 2, 0}, {"(555) 123-4567", 0, 0, 0}, {"(415) 555-2671 and 415-555-2671", 0, 2, 0}, {"+49 (0)30 1234567", 0, 1, 0},
		{"on 2026-12-25 and 25.12.2026 14:30", 0, 0, 0}, {"01.02.2026", 0, 0, 0}, {"Order 4000123412341235 is late", 0, 0, 0},
		{"Card 4111 1111 1111 1111, exp 12/27", 0, 0, 1}, {"4111-1111-1111-1111", 0, 0, 1}, {"Card ４１１１ １１１１ １１１１ １１１１", 0, 0, 1}, {"4111 1111\u200b 1111 1111", 0, 0, 1},
		{"0000 0000 0000 0000", 0, 0, 0}, {"72 in total, 36 a day, 1,000,000 people", 0, 0, 0}, {"০১৭১১ ১২৩৪৫৬", 0, 1, 0},
	} {
		if f := find(x.text, ""); f["email"] != x.email || f["phone"] != x.phone || f["card"] != x.card {
			t.Errorf("%q: %v", x.text, f)
		}
	}
	w := "Project Heron\n  \nÖl"
	for s, want := range map[string]int{"about project heron.": 1, "Project Herons": 0, "the ÖL price": 1, "Möl": 0, "PROJECT HERON and öl": 2, "İ project heron": 1} {
		if n := find(s, w)["words"]; n != want {
			t.Errorf("%q: %d", s, n)
		}
	}
}

func TestCompare(t *testing.T) {
	all := func(bs []Bit) (s string) {
		for _, b := range bs {
			s += b.Text
		}
		return
	}
	a, b := "The charge stays at 36 a day, <b>72</b> in total.", "Dear customer, the charge stays at 36 a day. Kind regards"
	l, r := compare(a, b)
	if all(l) != a || all(r) != b {
		t.Fatal(all(l), all(r))
	}
	found := false
	for _, x := range l {
		found = found || x.Same && strings.Contains(x.Text, "charge stays at 36 a day")
	}
	if !found {
		t.Error(l)
	}
	if l, r := compare("same", "same"); len(l) != 1 || !l[0].Same || !r[0].Same {
		t.Error(l, r)
	}
	if l, r := compare("", "x"); len(l) != 0 || len(r) != 1 || r[0].Same {
		t.Error(l, r)
	}
	long := strings.Repeat("ein Wort und noch eins. ", 9000)
	at := time.Now()
	if l, r := compare(long, "Vorher. "+long); all(l) != long || all(r) != "Vorher. "+long || time.Since(at) > 5*time.Second {
		t.Error("long texts", time.Since(at))
	}
	if l, _ := compare("Dear customer,\n\nred fox\nBye", "Dear customer,\nblue fox\n\nBye"); fmt.Sprint(l) != "[{Dear customer, true} {\n\nred fox\n false} {Bye true}]" {
		t.Error(l)
	}
	if x, y := onlyNumbers("72 in total, 10%", "10% off 36"); fmt.Sprint(x, y) != "[72] [36]" {
		t.Error(x, y)
	}
}

func TestScores(t *testing.T) {
	vs := []tallyVote{}
	for i := range 12 {
		best := "a"
		if i > 9 {
			best = "b"
		}
		vs = append(vs, tallyVote{parts: []string{"a", "b"}, best: best, ask: int64(i)})
	}
	vs = append(vs, tallyVote{parts: []string{"a", "c"}, best: "c"}, tallyVote{parts: []string{"a", "c"}})
	b := scoreboard(vs)
	if len(b) != 3 || b[0].Name != "a" || b[0].Best != 10 || b[0].Decided != 13 || b[0].Ties != 1 || b[0].Few || b[2].Name != "c" || !b[2].Few || b[2].Verdict != "Too few to say, 1 of 10" {
		t.Errorf("%+v %+v", b[0], b[2])
	}
	if l, h := wilson(5, 10); l < .23 || l > .24 || h < .76 || h > .77 {
		t.Error(l, h)
	}
	if p := pairs(vs, []string{"a", "b"}); p[0][1] != "10 of 12" || p[1][0] != "2 of 12" || p[0][0] != "" {
		t.Error(p)
	}
}

func TestReadChat(t *testing.T) {
	q, e := readChat([]byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi"}],"secret":1}],"max_tokens":5,"provider":{"order":["x"]},"models":["other"],"user":"ana","stream":true,"stream_options":{"include_usage":true,"x":1},"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object"},"evil":1}}],"temperature":0.5,"stop":"x"}`))
	if e != nil {
		t.Fatal(e)
	}
	if strings.Join(q.ignored, ",") != "models,provider,user" || q.most != 5 || !q.stream || !q.usage || q.extra["temperature"] != 0.5 {
		t.Errorf("%+v", q)
	}
	if s := fmt.Sprintf("%+v %+v", q.msgs, q.extra); strings.Contains(s, "secret") || strings.Contains(s, "evil") {
		t.Error(s)
	}
	for body, code := range map[string]string{`[]`: "invalid_json", `null`: "invalid_json", `{`: "invalid_json", `{"model":"m","messages":[]}`: "invalid_messages", `{"messages":[{"role":"user","content":"x"}]}`: "model_missing",
		`{"model":"m","messages":[{"role":"root","content":"x"}]}`: "invalid_messages", `{"model":"m","n":3,"messages":[{"role":"user","content":"x"}]}`: "invalid_field", `{"model":"m","max_tokens":-1,"messages":[{"role":"user","content":"x"}]}`: "invalid_field",
		`{"model":"m","max_tokens":1.5,"messages":[{"role":"user","content":"x"}]}`: "invalid_field", `{"model":"m","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"http://x"}}]}]}`: "only_text",
		`{"model":"m","tools":[{"type":"web_search"}],"messages":[{"role":"user","content":"x"}]}`: "invalid_field", `{"model":"m","temperature":9,"messages":[{"role":"user","content":"x"}]}`: "invalid_field", `{"model":"m","messages":[{"role":"user"}]}`: "invalid_messages"} {
		if _, e := readChat([]byte(body)); e == nil || e.code != code {
			t.Errorf("%s: %v", body, e)
		}
	}
}

// bench starts the product on an empty database.
func bench(t *testing.T) (*desk, int64) {
	t.Helper()
	files := fstest.MapFS{"templates/_x.html": {Data: []byte(`{{define "x"}}{{end}}`)}, "templates/a.html": {Data: []byte(`{{define "page"}}{{end}}`)}, "static/x": {Data: []byte("x")}}
	a, err := platform.New(platform.Config{DataDir: t.TempDir(), Secret: "test", AllowPrivateNet: true, BaseURL: "http://localhost"}, Brand, fs.FS(files))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	if err := Setup(ctx, a); err != nil {
		t.Fatal(err)
	}
	u, err := a.CreateUser("Ana", "ana@example.test", "long-enough-1", "user")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := a.CreateWorkspace("One", u)
	if err != nil {
		t.Fatal(err)
	}
	return newDesk(a), ws
}

func addModel(t *testing.T, d *desk, ws int64, in, out string) Row {
	t.Helper()
	id, err := d.a.DB.Insert("desk_models", Row{"workspace_id": ws, "conn_id": 1, "name": "M", "alias": "m" + platform.Token(3), "remote": "m", "created_at": 1})
	if err != nil {
		t.Fatal(err)
	}
	if in != "" {
		addPrice(t, d, ws, id, in, out, 1)
	}
	m, _ := d.a.DB.One("SELECT * FROM desk_models WHERE id=?", id)
	return m
}

func addPrice(t *testing.T, d *desk, ws, model int64, in, out string, from int64) {
	t.Helper()
	i, e1 := parseDec(in, 6)
	o, e2 := parseDec(out, 6)
	if e1 != nil || e2 != nil {
		t.Fatal(e1, e2)
	}
	if _, err := d.a.DB.Insert("desk_prices", Row{"workspace_id": ws, "model_id": model, "currency": "USD", "in_price": i, "out_price": o, "rate": 1000000, "valid_from": from, "created_by": 1, "created_at": from}); err != nil {
		t.Fatal(err)
	}
}

func TestBudgetHoldsUnderManyRequests(t *testing.T) {
	d, ws := bench(t)
	m := addModel(t, d, ws, "1", "1") // one millionth for each token
	who := spender{ws: ws, user: 1, name: "Ana"}
	_, _ = d.a.DB.Insert("desk_budgets", Row{"workspace_id": ws, "scope": "person", "ref": 0, "period": "day", "amount": 10 * one, "warn": 80, "hard": 1, "created_at": 1})
	var mu sync.Mutex
	var wg sync.WaitGroup
	open, refused := []int64{}, 0
	for range 60 { // each may cost up to 1, so ten fit
		wg.Go(func() {
			b, err := d.reserve(request{who: who, model: m, in: 600_000, out: 400_000})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				refused++
			} else {
				open = append(open, b.id)
			}
		})
	}
	wg.Wait()
	if len(open) != 10 || refused != 50 {
		t.Fatal(len(open), refused)
	}
	for _, id := range open { // settled twice at the same time, counted once
		for range 2 {
			wg.Go(func() { _, _ = d.settle(id, result{status: "done", in: 100_000, out: 100_000}) })
		}
	}
	wg.Wait()
	r, _ := d.a.DB.One("SELECT spent,held FROM desk_tally WHERE scope='person' AND length(period)=10")
	if r.I("spent") != 2*one || r.I("held") != 0 {
		t.Fatal(r)
	}
	if _, err := d.reserve(request{who: who, model: m, in: 8_000_001}); err == nil {
		t.Error("went over the budget")
	}
	if _, err := d.reserve(request{who: who, model: m, in: 8_000_000}); err != nil {
		t.Error("the exact rest must fit:", err)
	}
	free := addModel(t, d, ws, "0", "0")
	if _, err := d.reserve(request{who: who, model: free, in: 1}); err != nil {
		t.Error("a free model needs no room:", err)
	}
	if _, err := d.reserve(request{who: who, model: addModel(t, d, ws, "", ""), in: 1}); err == nil {
		t.Error("a model without a price passed a budget that stops")
	}
	if _, err := d.reserve(request{who: spender{ws: ws, prog: 5, name: "P"}, model: m, in: 9_000_000}); err != nil {
		t.Error("a budget for people stopped a program:", err)
	}
}

func TestPricesOverTime(t *testing.T) {
	d, ws := bench(t)
	m := addModel(t, d, ws, "1", "2")
	who := spender{ws: ws, user: 1, name: "Ana"}
	b1, err := d.reserve(request{who: who, model: m, in: 1000, out: 1000})
	if err != nil {
		t.Fatal(err)
	}
	addPrice(t, d, ws, m.I("id"), "5", "5", platform.Now()) // arrives while the call runs
	c1, _ := d.settle(b1.id, result{status: "done", in: 1000, out: 1000})
	b2, _ := d.reserve(request{who: who, model: m, in: 1000, out: 1000})
	c2, _ := d.settle(b2.id, result{status: "done", in: 1000, out: 1000})
	addPrice(t, d, ws, m.I("id"), "9", "9", 2) // an earlier date does not rewrite history
	addPrice(t, d, ws, m.I("id"), "7", "7", platform.Now()+9999)
	b3, _ := d.reserve(request{who: who, model: m, in: 1000, out: 1000})
	c3, _ := d.settle(b3.id, result{status: "done", in: 1000, out: 1000})
	if c1.I("book") != 3000000 || c2.I("book") != 10000000 || c3.I("book") != 10000000 {
		t.Error(c1.I("book"), c2.I("book"), c3.I("book"))
	}
	if n := d.a.DB.Int("SELECT spent FROM desk_tally WHERE scope='workspace' AND length(period)=7"); n != 23000000 {
		t.Error(n)
	}
}

func TestZonesAndRecovery(t *testing.T) {
	d, ws := bench(t)
	m := addModel(t, d, ws, "1", "1")
	at := time.Date(2026, 1, 31, 20, 30, 0, 0, time.UTC).Unix() // already February in Dhaka
	_, _ = d.a.DB.Insert("desk_calls", Row{"workspace_id": ws, "source": "desk", "user_id": 1, "who": "Ana", "model_id": m.I("id"), "model": "M", "conn": "", "status": "done", "book": 5, "day": "2026-01-31", "started_at": at})
	dhaka, _ := time.LoadLocation("Asia/Dhaka")
	for _, x := range []struct {
		l     *time.Location
		month string
	}{{time.UTC, "2026-01"}, {dhaka, "2026-02"}, {time.UTC, "2026-01"}} {
		if err := d.rebuild(ws, x.l); err != nil {
			t.Fatal(err)
		}
		if n := d.a.DB.Int("SELECT spent FROM desk_tally WHERE scope='person' AND period=?", x.month); n != 5 || d.a.DB.Int("SELECT COUNT(*) FROM desk_tally") != 4 {
			t.Error(x.month, n)
		}
	}
	b, err := d.reserve(request{who: spender{ws: ws, user: 1, name: "Ana"}, model: m, in: 700, out: 300})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.rebuild(ws, dhaka); err != nil { // the zone changes while a call runs
		t.Fatal(err)
	}
	if err := newDesk(d.a).recover(); err != nil {
		t.Fatal(err)
	}
	c, _ := d.a.DB.One("SELECT * FROM desk_calls WHERE id=?", b.id)
	if c.S("status") != "stopped" || c.I("book") != 1000000 || d.a.DB.Int("SELECT SUM(held) FROM desk_tally") != 0 || d.a.DB.Int("SELECT spent FROM desk_tally WHERE scope='workspace' AND length(period)=10 ORDER BY period DESC") != 1000000 {
		t.Error(c)
	}
	if _, err := d.settle(b.id, result{status: "done", in: 1}); err != nil {
		t.Error(err)
	}
	if n := d.a.DB.Int("SELECT book FROM desk_calls WHERE id=?", b.id); n != 1000000 {
		t.Error("settled after the recovery", n)
	}
}

func TestRelay(t *testing.T) {
	const line = "data: {\"choices\":[{\"delta\":{\"content\":\"%s\"}}]}\n\n"
	var now, auth atomic.Value
	auth.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.Store(r.Header.Get("Authorization"))
		mode := now.Load().(string)
		say := func(s string, a ...any) { fmt.Fprintf(w, s, a...); w.(http.Flusher).Flush() }
		if mode == "redirect" {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		if mode == "refused" {
			http.Error(w, `{"error":"bad key KEY-123"}`, 401)
			return
		}
		if mode == "plain" {
			w.Header().Set("Content-Type", "application/json")
			say(`{"choices":[{"message":{"content":"all at once"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if mode == "silent" {
			for range 50 {
				say(": still here\n\n")
				time.Sleep(20 * time.Millisecond)
			}
			return
		}
		say(line, "one ")
		switch mode {
		case "good":
			say("data: {broken\n\n")
			say(line, "two")
			say("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"length\"}],\"usage\":null}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":9,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n")
		case "nonsense":
			say("data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":-9,\"completion_tokens\":1e300}}\n\n")
		case "stall":
			time.Sleep(600 * time.Millisecond)
		case "error":
			say("data: {\"error\":{\"message\":\"KEY-123 overloaded\"}}\n\n")
		case "huge line":
			say("data: %s\n\n", strings.Repeat("x", 2<<20))
		case "endless":
			for range 3000 {
				if _, err := fmt.Fprintf(w, line, strings.Repeat("y", 1000)); err != nil {
					return
				}
			}
		}
	}))
	defer srv.Close()
	run := func(s string, private bool) (string, agent.Outcome, error) {
		now.Store(s)
		text := ""
		o, err := agent.Model{Base: srv.URL, Key: "KEY-123", Name: "m", AllowPrivate: private}.Relay(context.Background(), map[string]any{}, agent.Limits{First: 250 * time.Millisecond, Stall: 250 * time.Millisecond, Total: 5 * time.Second, Text: 50000}, func(p agent.Piece) error { text += p.Text; return nil })
		return text, o, err
	}
	if s, o, err := run("good", true); err != nil || s != "one two" || !o.Reported || o.In != 9 || o.Out != 2 || o.Finish != "length" || o.Broken != 1 || auth.Load() != "Bearer KEY-123" {
		t.Errorf("%q %+v %v", s, o, err)
	}
	if s, o, err := run("plain", true); err != nil || s != "all at once" || o.Out != 4 {
		t.Errorf("%q %+v %v", s, o, err)
	}
	if _, o, err := run("nonsense", true); err != nil || o.Reported {
		t.Errorf("%+v %v", o, err)
	}
	for m, want := range map[string]string{"stall": "stopped in the middle", "error": "reported an error", "early": "ended the answer early", "huge line": "too large", "endless": "longer than this server accepts", "silent": "did not answer in time", "refused": "refused the key", "redirect": "not followed"} {
		s, o, err := run(m, true)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "KEY-123") || o.Total > 3*time.Second {
			t.Errorf("%s: %+v %v", m, o, err)
		}
		if free := m == "refused" || m == "redirect"; o.Free != free || (s != "") == (free || m == "silent") {
			t.Errorf("%s: free %v, text %d", m, o.Free, len(s))
		}
	}
	auth.Store("")
	if _, o, err := run("good", false); err == nil || !strings.Contains(err.Error(), "private") || !o.Free || auth.Load() != "" {
		t.Errorf("a private address was reached: %v", err)
	}
}

func TestRetention(t *testing.T) {
	d, ws := bench(t)
	old := platform.Now() - 100*86400
	for _, at := range []int64{old, platform.Now()} {
		id, _ := d.a.DB.Insert("desk_asks", Row{"workspace_id": ws, "user_id": 1, "title": "Secret title", "kind": "paste", "created_at": at, "updated_at": at})
		tid, _ := d.a.DB.Insert("desk_turns", Row{"workspace_id": ws, "ask_id": id, "n": 1, "prompt": "p", "created_at": at})
		_, _ = d.a.DB.Insert("desk_answers", Row{"workspace_id": ws, "ask_id": id, "turn_id": tid, "seat_id": 1, "body": "b", "status": "typed", "created_at": at})
		_, _ = d.a.DB.Insert("desk_texts", Row{"workspace_id": ws, "call_id": id, "question": "q", "created_at": at})
	}
	d.settings(ws)
	d.sweep()
	for q, want := range map[string]int64{"desk_asks WHERE title='Secret title'": 1, "desk_turns WHERE prompt<>''": 1, "desk_answers WHERE body<>''": 1, "desk_texts": 1, "desk_asks": 2} {
		if n := d.a.DB.Int("SELECT COUNT(*) FROM " + q); n != want {
			t.Error(q, n)
		}
	}
}
