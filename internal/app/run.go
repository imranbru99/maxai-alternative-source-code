package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/agent"
	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// job is one answer while it is written.
type job struct {
	mu     sync.Mutex
	text   strings.Builder
	first  time.Duration
	done   bool
	call   Row
	status string
	note   string
	cancel context.CancelFunc
}

func (j *job) add(s string) {
	j.mu.Lock()
	j.text.WriteString(s)
	j.mu.Unlock()
}

// from returns what was written after a position. The text only grows, so a position stays valid.
func (j *job) from(at int) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if s := j.text.String(); at < len(s) {
		return s[at:]
	}
	return ""
}

type pending struct {
	answer, ask int64
	model       Row
	msgs        []agent.Message
	who         spender
	finds       string
	keep        bool // write the text to the database
}

// bound returns the most input tokens a list of messages can have.
func bound(msgs []agent.Message) int64 {
	n := int64(64)
	for _, m := range msgs {
		n += 16 + most(m.Role) + most(m.Content)
	}
	return n
}

func size(msgs []agent.Message) int64 {
	n := int64(3)
	for _, m := range msgs {
		n += 4 + guess(m.Content)
	}
	return n
}

// start writes answers in the background. Closing the browser does not stop them.
func (d *desk) start(ps []pending) {
	for _, p := range ps {
		ctx, cancel := context.WithCancel(context.Background())
		j := &job{cancel: cancel, status: "open"}
		d.mu.Lock()
		d.jobs[p.answer] = j
		d.mu.Unlock()
		go func() {
			defer cancel()
			status, note, call := "failed", "Something went wrong on this server.", Row(nil)
			defer func() {
				if v := recover(); v != nil {
					slog.Error("answer", "value", v)
				}
				d.finish(p, j, status, note, call)
			}()
			status, note, call = d.write(ctx, p, j)
		}()
	}
}

func (d *desk) finish(p pending, j *job, status, note string, call Row) {
	j.mu.Lock()
	text := j.text.String()
	j.mu.Unlock()
	key := "a" + itoa(p.answer)
	if !p.keep {
		d.keepBriefly(key, text)
		text = ""
	}
	if _, err := d.a.DB.Run("UPDATE desk_answers SET body=?,status=?,note=?,call_id=? WHERE id=?", text, status, note, call.I("id"), p.answer); err != nil {
		slog.Error("answer not stored", "err", err)
	}
	_, _ = d.a.DB.Run("UPDATE desk_asks SET updated_at=? WHERE id=?", platform.Now(), p.ask)
	j.mu.Lock()
	j.done, j.status, j.note, j.call = true, status, note, call
	j.mu.Unlock()
	time.AfterFunc(time.Minute, func() { d.mu.Lock(); delete(d.jobs, p.answer); d.mu.Unlock() })
}

// write makes one call: hold money, ask, count, settle.
func (d *desk) write(ctx context.Context, p pending, j *job) (status, note string, call Row) {
	conn, err := d.a.DB.One("SELECT * FROM desk_conns WHERE id=? AND workspace_id=?", p.model.I("conn_id"), p.who.ws)
	if err != nil || conn == nil || !conn.B("active") || !p.model.B("active") {
		return "failed", "This model or its connection is switched off.", nil
	}
	if n := p.model.I("context"); n > 0 && size(p.msgs)+p.model.I("max_out") > n {
		return "failed", "The question is too long for the context size of this model.", nil
	}
	b, err := d.reserve(request{who: p.who, model: p.model, conn: conn.S("name"), in: bound(p.msgs), out: p.model.I("max_out"), finds: p.finds})
	var be budgetError
	if errors.As(err, &be) {
		return "failed", be.Error(), nil
	} else if err != nil {
		slog.Error("reserve", "err", err)
		return "failed", "The money for this answer could not be held, so it was not sent.", nil
	}
	if err := d.a.Spend(p.who.ws, "calls", 1); err != nil {
		_, _ = d.settle(b.id, result{status: "refused", note: "The plan has no calls left. Nothing was sent."})
		return "failed", err.Error(), nil
	}
	body := map[string]any{"messages": p.msgs}
	o, err := d.relay(ctx, conn, p.model, body, p.model.I("max_out"), func(x agent.Piece) error {
		j.add(x.Text)
		return nil
	})
	r := outcome(o, err, size(p.msgs), j.from(0))
	call, serr := d.settle(b.id, r)
	if serr != nil {
		slog.Error("settle", "err", serr)
	}
	if o.Started {
		j.mu.Lock()
		j.first = o.First
		j.mu.Unlock()
	}
	return r.status, r.note, call
}

// relay sends one request to a model.
func (d *desk) relay(ctx context.Context, conn, model Row, body map[string]any, most int64, emit func(agent.Piece) error) (agent.Outcome, error) {
	body["model"], body["stream"] = model.S("remote"), true
	body[model.S("cap_field")] = most
	if model.B("ask_usage") {
		body["stream_options"] = map[string]any{"include_usage": true}
	}
	return d.connection(conn).Relay(ctx, body, d.lim, emit)
}

// outcome turns what happened into the numbers to record. Without numbers from the service they are estimated.
// A request that was refused or never sent costs nothing.
func outcome(o agent.Outcome, err error, in int64, text string) result {
	r := result{status: "done", in: o.In, out: o.Out, counted: "reported", first: o.First, total: o.Total}
	if !o.Reported {
		r.counted, r.in, r.out = "estimate", in, guess(text)
	}
	switch {
	case err != nil:
		r.status, r.note = "failed", upper(err.Error())+"."
		if errors.Is(err, context.Canceled) {
			r.status, r.note = "stopped", "Stopped by request."
		}
		if o.Free && !o.Reported {
			r.in, r.out, r.counted = 0, 0, ""
		}
	case o.Finish == "length":
		r.note = "The answer reached the longest length that is set for this model."
	case o.Finish == "content_filter":
		r.note = "The service held back a part of this answer."
	}
	return r
}

// live sends the growing answers of one question to a browser.
func (d *desk) live(c *platform.Ctx, ask Row, hidden bool) error {
	rs, err := d.a.DB.All("SELECT id FROM desk_answers WHERE ask_id=? AND status='open'", ask.I("id"))
	if err != nil {
		return err
	}
	h := c.W.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	type watch struct {
		id   int64
		at   int
		j    *job
		told bool
	}
	ws := []*watch{}
	d.mu.Lock()
	for _, r := range rs {
		ws = append(ws, &watch{id: r.I("id"), j: d.jobs[r.I("id")]})
	}
	d.mu.Unlock()
	send := func(event string, v Row) bool {
		b, _ := json.Marshal(v)
		_, err := c.W.Write([]byte("event: " + event + "\ndata: " + string(b) + "\n\n"))
		return err == nil && flush(c)
	}
	if !send("open", Row{"n": len(ws)}) {
		return nil
	}
	set, quiet := d.settings(c.WSID()), time.Now()
	for {
		left := 0
		for _, w := range ws {
			if w.told {
				continue
			}
			if w.j == nil { // finished between the page and this request
				w.told = true
				continue
			}
			w.j.mu.Lock()
			done, first, note, call, status := w.j.done, w.j.first, w.j.note, w.j.call, w.j.status
			w.j.mu.Unlock()
			if t := w.j.from(w.at); t != "" {
				if w.at += len(t); !send("text", Row{"id": w.id, "t": t}) {
					return nil
				}
				quiet = time.Now()
			}
			if !done {
				left++
				continue
			}
			w.told = true
			x := Row{"id": w.id, "status": status}
			if !hidden {
				x["note"], x["first"] = note, clock(first.Milliseconds())
				if call != nil {
					d.dress(call, set)
					x["total"], x["price"] = call["total"], call["price"]
				}
			}
			if !send("done", x) {
				return nil
			}
		}
		if left == 0 {
			send("end", Row{})
			return nil
		}
		if time.Since(quiet) > 15*time.Second {
			if _, err := c.W.Write([]byte(": wait\n\n")); err != nil || !flush(c) {
				return nil
			}
			quiet = time.Now()
		}
		select {
		case <-c.R.Context().Done():
			return nil
		case <-time.After(70 * time.Millisecond):
		}
	}
}
