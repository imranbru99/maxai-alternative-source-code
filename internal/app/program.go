package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/agent"
	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// The address for programs understands the common chat completions form. A request is read into the
// types below and written anew, so nothing that is not listed here ever reaches a model service.

type part struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chatMessage struct {
	Role    string     `json:"role"`
	Content any        `json:"content"`
	Name    string     `json:"name,omitempty"`
	Calls   []toolCall `json:"tool_calls,omitempty"`
	CallID  string     `json:"tool_call_id,omitempty"`
	text    string
}

type function struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
		Strict      *bool           `json:"strict,omitempty"`
	} `json:"function"`
}

type chatRequest struct {
	model   string
	msgs    []chatMessage
	extra   map[string]any // checked settings that are passed on
	most    int64
	stream  bool
	usage   bool
	ignored []string
	text    string // everything that can carry data, for the rules
	bytes   int64
}

type apiError struct {
	status     int
	code, text string
}

func (e *apiError) Error() string { return e.text }

func bad(code, text string) *apiError { return &apiError{400, code, text} }

var ownFields = []string{"model", "messages", "stream", "stream_options", "max_tokens", "max_completion_tokens", "n", "temperature", "top_p", "presence_penalty", "frequency_penalty", "stop", "seed", "response_format", "tools", "tool_choice", "parallel_tool_calls", "reasoning_effort"}

func readChat(raw []byte) (*chatRequest, *apiError) {
	var f map[string]json.RawMessage
	if json.Unmarshal(raw, &f) != nil || f == nil {
		return nil, bad("invalid_json", "Send one JSON object.")
	}
	for k, v := range f {
		if string(v) == "null" {
			delete(f, k)
		}
	}
	q := &chatRequest{extra: map[string]any{}}
	get := func(k string, to any) *apiError {
		if v, ok := f[k]; ok && json.Unmarshal(v, to) != nil {
			return bad("invalid_field", "The field "+k+" has the wrong form.")
		}
		return nil
	}
	for k := range f {
		if !slices.Contains(ownFields, k) {
			q.ignored = append(q.ignored, platform.Trunc(40, strings.Map(func(r rune) rune {
				if r > 32 && r < 127 && r != ',' {
					return r
				}
				return '_'
			}, k)))
		}
	}
	slices.Sort(q.ignored)
	n, most, most2 := int64(1), int64(0), int64(0)
	var opts struct {
		Usage bool `json:"include_usage"`
	}
	for _, x := range []struct {
		k  string
		to any
	}{{"model", &q.model}, {"stream", &q.stream}, {"stream_options", &opts}, {"n", &n}, {"max_tokens", &most}, {"max_completion_tokens", &most2}} {
		if e := get(x.k, x.to); e != nil {
			return nil, e
		}
	}
	q.usage = opts.Usage
	if n != 1 {
		return nil, bad("invalid_field", "Only one answer for each request is possible, so n must be 1.")
	}
	if q.most = most; most2 > 0 {
		q.most = most2
	}
	if q.most < 0 || most2 < 0 {
		return nil, bad("invalid_field", "max_tokens must be a number above 0.")
	}
	if q.model == "" {
		return nil, bad("model_missing", "Name a model. GET /models lists the ones for this key.")
	}
	var in []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
		Name    string          `json:"name"`
		Calls   []toolCall      `json:"tool_calls"`
		CallID  string          `json:"tool_call_id"`
	}
	if e := get("messages", &in); e != nil {
		return nil, e
	}
	if len(in) == 0 || len(in) > 2000 {
		return nil, bad("invalid_messages", "Send between 1 and 2000 messages.")
	}
	var all strings.Builder
	for i, m := range in {
		if !slices.Contains([]string{"system", "developer", "user", "assistant", "tool"}, m.Role) {
			return nil, bad("invalid_messages", fmt.Sprintf("Message %d has an unknown role.", i+1))
		}
		out := chatMessage{Role: m.Role, Name: m.Name, Calls: m.Calls, CallID: m.CallID}
		var s string
		var ps []part
		switch {
		case len(m.Content) == 0 || string(m.Content) == "null":
			if len(m.Calls) == 0 {
				return nil, bad("invalid_messages", fmt.Sprintf("Message %d has no content.", i+1))
			}
		case json.Unmarshal(m.Content, &s) == nil:
			out.Content, out.text = s, s
		case json.Unmarshal(m.Content, &ps) == nil:
			for _, p := range ps {
				if p.Type != "text" {
					return nil, bad("only_text", "Only text can be sent, because the cost of pictures, sound and files cannot be held against a budget before the call.")
				}
				out.text += p.Text + "\n"
			}
			out.Content = ps
		default:
			return nil, bad("invalid_messages", fmt.Sprintf("Message %d has content of the wrong form.", i+1))
		}
		all.WriteString(out.text + "\n" + m.Name + "\n")
		for j := range out.Calls {
			out.Calls[j].Type = "function"
			all.WriteString(out.Calls[j].Function.Arguments + "\n")
		}
		q.msgs = append(q.msgs, out)
	}
	for _, x := range []struct {
		k      string
		lo, hi float64
	}{{"temperature", 0, 2}, {"top_p", 0, 1}, {"presence_penalty", -2, 2}, {"frequency_penalty", -2, 2}} {
		var v *float64
		if e := get(x.k, &v); e != nil {
			return nil, e
		}
		if v != nil {
			if *v < x.lo || *v > x.hi {
				return nil, bad("invalid_field", fmt.Sprintf("%s must be between %g and %g.", x.k, x.lo, x.hi))
			}
			q.extra[x.k] = *v
		}
	}
	if v, ok := f["stop"]; ok {
		var s string
		var l []string
		if json.Unmarshal(v, &s) == nil {
			l = []string{s}
		} else if json.Unmarshal(v, &l) != nil || len(l) > 4 {
			return nil, bad("invalid_field", "stop must be a text or a list of up to four texts.")
		}
		q.extra["stop"] = l
	}
	var seed *int64
	var side *bool
	var effort string
	for k, to := range map[string]any{"seed": &seed, "parallel_tool_calls": &side, "reasoning_effort": &effort} {
		if e := get(k, to); e != nil {
			return nil, e
		}
	}
	if seed != nil {
		q.extra["seed"] = *seed
	}
	if effort != "" {
		if !slices.Contains([]string{"none", "minimal", "low", "medium", "high"}, effort) {
			return nil, bad("invalid_field", "reasoning_effort must be none, minimal, low, medium or high.")
		}
		q.extra["reasoning_effort"] = effort
	}
	if _, ok := f["response_format"]; ok {
		var r struct {
			Type   string          `json:"type"`
			Schema json.RawMessage `json:"json_schema,omitempty"`
		}
		if e := get("response_format", &r); e != nil || !slices.Contains([]string{"text", "json_object", "json_schema"}, r.Type) {
			return nil, bad("invalid_field", "response_format has the wrong form.")
		}
		q.extra["response_format"] = r
	}
	var ts []function
	if e := get("tools", &ts); e != nil {
		return nil, e
	}
	if len(ts) > 0 {
		for _, t := range ts {
			if t.Type != "function" || t.Function.Name == "" {
				return nil, bad("invalid_field", "Only tools of the type function are possible. Tools that a service runs itself can cost extra.")
			}
		}
		q.extra["tools"] = ts
		if side != nil {
			q.extra["parallel_tool_calls"] = *side
		}
		if v, ok := f["tool_choice"]; ok {
			var s string
			var t struct {
				Type     string `json:"type"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			}
			if json.Unmarshal(v, &s) == nil && slices.Contains([]string{"none", "auto", "required"}, s) {
				q.extra["tool_choice"] = s
			} else if json.Unmarshal(v, &t) == nil && t.Type == "function" && t.Function.Name != "" {
				q.extra["tool_choice"] = t
			} else {
				return nil, bad("invalid_field", "tool_choice has the wrong form.")
			}
		}
	}
	b, _ := json.Marshal([]any{q.msgs, q.extra})
	q.bytes = int64(len(b))
	if x, ok := q.extra["tools"]; ok {
		t, _ := json.Marshal(x)
		all.Write(t)
	}
	if x, ok := q.extra["response_format"]; ok {
		t, _ := json.Marshal(x)
		all.Write(t)
	}
	q.text = all.String()
	return q, nil
}

func refuse(w http.ResponseWriter, e *apiError) {
	kind := "invalid_request_error"
	switch {
	case e.status == 401:
		kind = "authentication_error"
	case e.status == 402:
		kind = "budget_error"
	case e.status == 403:
		kind = "permission_error"
	case e.status == 429:
		kind = "rate_limit_error"
	case e.status >= 500:
		kind = "service_error"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(e.status)
	_ = json.NewEncoder(w).Encode(Row{"error": Row{"message": e.text, "type": kind, "code": e.code, "param": nil}})
}

// program finds the program that a request belongs to.
func (d *desk) program(c *platform.Ctx) (Row, *apiError) {
	key, ok := strings.CutPrefix(c.R.Header.Get("Authorization"), "Bearer ")
	no := &apiError{401, "invalid_key", "This key is not known, has ended or is switched off."}
	if !ok || !strings.HasPrefix(key, "sy_") {
		return nil, &apiError{401, "key_missing", "Send the key of a program: Authorization: Bearer sy_…"}
	}
	p, err := d.a.DB.One("SELECT p.*,w.status AS ws_status FROM desk_progs p JOIN workspaces w ON w.id=p.workspace_id WHERE p.hash=?", platform.Hash(key))
	if err != nil || p == nil || !p.B("active") || p.I("ends_at") > 0 && p.I("ends_at") <= platform.Now() {
		if !d.a.Allow("badkey:"+c.IP(), 60, time.Minute) {
			return nil, &apiError{429, "too_many", "Too many requests with a wrong key."}
		}
		return nil, no
	}
	if p.S("ws_status") != "active" {
		return nil, &apiError{403, "workspace_suspended", "This workspace is suspended."}
	}
	if !d.a.Allow("prog:"+p.S("id"), int(max(1, p.I("per_minute"))), time.Minute) {
		return nil, &apiError{429, "too_many", fmt.Sprintf("This program may send %d requests a minute.", p.I("per_minute"))}
	}
	_, _ = d.a.DB.Run("UPDATE desk_progs SET last_used=? WHERE id=? AND last_used<?", platform.Now(), p.I("id"), platform.Now()-30)
	return p, nil
}

func (d *desk) allowed(prog int64) ([]Row, error) {
	return d.a.DB.All("SELECT m.* FROM desk_prog_models x JOIN desk_models m ON m.id=x.model_id JOIN desk_conns k ON k.id=m.conn_id WHERE x.prog_id=? AND m.active=1 AND k.active=1 ORDER BY x.pos", prog)
}

func (d *desk) programRoutes() {
	d.a.Public("GET /api/v1/desk/models", func(c *platform.Ctx) error {
		p, e := d.program(c)
		if e != nil {
			refuse(c.W, e)
			return nil
		}
		ms, err := d.allowed(p.I("id"))
		if err != nil {
			return err
		}
		out := []Row{}
		for _, m := range ms {
			out = append(out, Row{"id": m.S("alias"), "object": "model", "created": m.I("created_at"), "owned_by": "workspace"})
		}
		return c.JSON(200, Row{"object": "list", "data": out})
	})
	d.a.Public("POST /api/v1/desk/chat/completions", d.chat)
	d.programPages()
}

func (d *desk) chat(c *platform.Ctx) error {
	p, e := d.program(c)
	if e != nil {
		refuse(c.W, e)
		return nil
	}
	raw, err := io.ReadAll(c.R.Body)
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			refuse(c.W, &apiError{413, "too_large", "The request is larger than this server accepts."})
			return nil
		}
		return nil // the sender went away
	}
	q, e := readChat(raw)
	if e != nil {
		refuse(c.W, e)
		return nil
	}
	if len(q.ignored) > 0 {
		c.W.Header().Set("X-Steelyard-Ignored", platform.Trunc(300, strings.Join(q.ignored, ",")))
	}
	ms, err := d.allowed(p.I("id"))
	if err != nil {
		return err
	}
	at := slices.IndexFunc(ms, func(m Row) bool { return m.S("alias") == q.model })
	if at < 0 { // the same words for a model that does not exist and for one that this key may not use
		refuse(c.W, &apiError{403, "model_not_allowed", "This key has no model with that name. GET /models lists the ones it may use."})
		return nil
	}
	try := []Row{ms[at]}
	if p.B("fallback") {
		for i, m := range ms {
			if i != at && len(try) < 3 {
				try = append(try, m)
			}
		}
	}
	models := []int64{}
	for _, m := range ms {
		models = append(models, m.I("id"))
	}
	v, err := d.judge(p.I("workspace_id"), p.S("labels"), q.text, models)
	if err != nil {
		return err
	}
	if x := v.stop[try[0].I("id")]; len(x) > 0 {
		refuse(c.W, &apiError{403, "data_rule", "Nothing was sent. The rule “" + strings.Join(x, "”, “") + "” does not allow this text for this model."})
		return nil
	}
	if x := v.warn[try[0].I("id")]; len(x) > 0 {
		c.W.Header().Set("X-Steelyard-Warning", "data-rule")
	}
	defer func() { _ = http.NewResponseController(c.W).SetWriteDeadline(time.Time{}) }() // the line may carry another request
	a := &answerer{c: c, q: q, id: "chatcmpl-" + platform.Token(12), at: platform.Now()}
	var last *apiError
	for i, m := range try {
		if i > 0 && len(v.stop[m.I("id")]) > 0 {
			continue
		}
		var again bool
		if last, again = d.attempt(a, p, m, q, strings.Join(v.found, "; "), int64(i+1)); last == nil || !again {
			break
		}
	}
	if last != nil && !a.sent && c.R.Context().Err() == nil {
		refuse(c.W, last)
	}
	return nil
}

// attempt asks one model. again reports whether another model may be tried.
func (d *desk) attempt(a *answerer, p, m Row, q *chatRequest, finds string, n int64) (e *apiError, again bool) {
	conn, err := d.a.DB.One("SELECT * FROM desk_conns WHERE id=? AND workspace_id=?", m.I("conn_id"), p.I("workspace_id"))
	if err != nil || conn == nil {
		return &apiError{502, "model_unavailable", "This model is not available."}, true
	}
	most := m.I("max_out")
	if q.most > 0 {
		most = min(most, q.most)
	}
	in := int64(3)
	for _, x := range q.msgs {
		in += 4 + guess(x.text)
	}
	if t := q.bytes - int64(len(q.text)); t > 0 && q.extra["tools"] != nil {
		in += t / 4
	}
	if w := m.I("context"); w > 0 && in+most > w {
		return bad("context_length_exceeded", "The messages and the longest answer do not fit into the context size of this model."), false
	}
	rq := request{who: spender{ws: p.I("workspace_id"), prog: p.I("id"), name: p.S("name")}, model: m, conn: conn.S("name"), in: q.bytes + int64(len(q.msgs))*16 + 64, out: most, finds: finds, attempt: n}
	keep := p.B("texts") && d.settings(p.I("workspace_id")).B("texts")
	if keep {
		rq.question = platform.Trunc(longest, q.shown())
	}
	b, err := d.reserve(rq)
	var be budgetError
	if errors.As(err, &be) {
		return &apiError{402, "budget_reached", be.Error()}, false
	} else if err != nil {
		slog.Error("reserve", "err", err)
		return &apiError{500, "server_error", "The money for this request could not be held, so it was not sent."}, false
	}
	if err := d.a.Spend(p.I("workspace_id"), "calls", 1); err != nil {
		_, _ = d.settle(b.id, result{status: "refused", note: "The plan has no calls left. Nothing was sent."})
		return &apiError{402, "plan_limit", err.Error()}, false
	}
	body := map[string]any{"messages": q.msgs}
	for k, v := range q.extra {
		body[k] = v
	}
	a.model, a.calls = m.S("alias"), nil
	a.text.Reset()
	o, err := d.relay(a.c.R.Context(), conn, m, body, most, a.piece)
	written := a.text.String()
	for _, t := range a.calls {
		written += t.Function.Name + t.Function.Arguments
	}
	r := outcome(o, err, in, written)
	if keep {
		r.answer = written
	}
	call, serr := d.settle(b.id, r)
	if serr != nil {
		slog.Error("settle", "err", serr)
	}
	if err == nil {
		a.end(o, r, call)
		return nil, false
	}
	var f *agent.Failure
	errors.As(err, &f)
	e = &apiError{502, "model_failed", r.note}
	if f != nil && f.Status == 400 || f != nil && f.Status == 422 {
		return &apiError{400, "model_refused", r.note}, false
	}
	if a.sent {
		a.broken(e)
		return e, false
	}
	return e, a.c.R.Context().Err() == nil
}

func (q *chatRequest) shown() string {
	var b strings.Builder
	for _, m := range q.msgs {
		b.WriteString(m.Role + ": " + strings.TrimSpace(m.text))
		for _, t := range m.Calls {
			b.WriteString(" " + t.Function.Name + t.Function.Arguments)
		}
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

// answerer writes the answer in the common form, whole or in pieces.
type answerer struct {
	c     *platform.Ctx
	q     *chatRequest
	id    string
	at    int64
	model string
	sent  bool // something has reached the program, so no other model may take over
	text  strings.Builder
	calls []agent.Delta
}

func (a *answerer) line(choice []any, usage any) error {
	rc := http.NewResponseController(a.c.W)
	_ = rc.SetWriteDeadline(time.Now().Add(30 * time.Second)) // a program that stops reading does not hold the line
	if !a.sent {
		h := a.c.W.Header()
		h.Set("Content-Type", "text/event-stream; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		h.Set("X-Steelyard-Model", a.model)
		a.sent = true
	}
	x := Row{"id": a.id, "object": "chat.completion.chunk", "created": a.at, "model": a.model, "choices": choice}
	if usage != nil {
		x["usage"] = usage
	}
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	if _, err := a.c.W.Write([]byte("data: " + string(b) + "\n\n")); err != nil {
		return err
	}
	return rc.Flush()
}

func (a *answerer) piece(x agent.Piece) error {
	a.text.WriteString(x.Text)
	for _, t := range x.Calls {
		if t.Index < 0 || t.Index > 127 {
			continue
		}
		i := slices.IndexFunc(a.calls, func(y agent.Delta) bool { return y.Index == t.Index })
		if i < 0 {
			a.calls = append(a.calls, agent.Delta{Index: t.Index, Type: "function"})
			i = len(a.calls) - 1
		}
		y := &a.calls[i]
		if t.ID != "" {
			y.ID = t.ID
		}
		y.Function.Name += t.Function.Name
		y.Function.Arguments += t.Function.Arguments
	}
	if !a.q.stream {
		return nil
	}
	delta := Row{}
	if !a.sent {
		delta["role"] = "assistant"
	}
	if x.Text != "" || len(x.Calls) == 0 {
		delta["content"] = x.Text
	}
	if len(x.Calls) > 0 {
		delta["tool_calls"] = x.Calls
	}
	return a.line([]any{Row{"index": 0, "delta": delta, "finish_reason": nil}}, nil)
}

func (a *answerer) end(o agent.Outcome, r result, call Row) {
	why := o.Finish
	if why == "" {
		why = "stop"
	}
	usage := Row{"prompt_tokens": r.in, "completion_tokens": r.out, "total_tokens": r.in + r.out}
	if a.q.stream {
		_ = a.line([]any{Row{"index": 0, "delta": Row{}, "finish_reason": why}}, nil)
		if a.q.usage {
			_ = a.line([]any{}, usage)
		}
		_, _ = a.c.W.Write([]byte("data: [DONE]\n\n"))
		flush(a.c)
		return
	}
	msg := Row{"role": "assistant", "content": a.text.String()}
	if len(a.calls) > 0 {
		out := []any{}
		for _, t := range a.calls {
			out = append(out, Row{"id": t.ID, "type": "function", "function": Row{"name": t.Function.Name, "arguments": t.Function.Arguments}})
		}
		msg["tool_calls"] = out
		if a.text.Len() == 0 {
			msg["content"] = nil
		}
	}
	a.c.W.Header().Set("X-Steelyard-Model", a.model)
	a.c.W.Header().Set("X-Steelyard-Tokens", r.counted)
	if call.I("price_id") > 0 {
		a.c.W.Header().Set("X-Steelyard-Cost", dec(call.I("book"), costPlaces, 2))
	}
	a.sent = true
	_ = a.c.JSON(200, Row{"id": a.id, "object": "chat.completion", "created": a.at, "model": a.model, "choices": []any{Row{"index": 0, "message": msg, "finish_reason": why}}, "usage": usage})
}

// broken tells a program that the rest of an answer is missing.
func (a *answerer) broken(e *apiError) {
	b, _ := json.Marshal(Row{"error": Row{"message": e.text, "type": "service_error", "code": "answer_incomplete"}})
	_, _ = a.c.W.Write([]byte("data: " + string(b) + "\n\n"))
	flush(a.c)
}

func (d *desk) programPages() {
	a := d.a
	a.Member("GET /app/programs", "manager", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		rs, err := a.DB.All("SELECT p.id,p.name,p.note,p.prefix,p.active,p.last_used,p.ends_at,p.fallback,(SELECT COUNT(*) FROM desk_prog_models WHERE prog_id=p.id) AS models,COALESCE((SELECT spent FROM desk_tally WHERE workspace_id=p.workspace_id AND scope='program' AND ref=p.id AND period=?),0) AS spent FROM desk_progs p WHERE p.workspace_id=? ORDER BY p.name", dayOf(platform.Now(), zone(set))[:7], c.WSID())
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["month"] = amount(r.I("spent"), set.S("currency"))
			r["ended"] = r.I("ends_at") > 0 && r.I("ends_at") <= platform.Now()
		}
		return c.Render("programs", Row{"Title": "Programs", "Rows": rs})
	})
	form := func(c *platform.Ctx, r Row, key string) error {
		ms, err := a.DB.All("SELECT m.id,m.name,m.alias,m.active,COALESCE(x.pos,0) AS pos FROM desk_models m LEFT JOIN desk_prog_models x ON x.model_id=m.id AND x.prog_id=? WHERE m.workspace_id=? ORDER BY x.pos IS NULL,x.pos,m.name", r.I("id"), c.WSID())
		if err != nil {
			return err
		}
		rules, err := a.DB.All("SELECT id,name,act FROM desk_rules WHERE workspace_id=? AND active=1 ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		for _, x := range rules {
			x["on"] = slices.Contains(ids(r.S("labels")), x.I("id"))
		}
		delete(r, "hash")
		set, title, example := d.settings(c.WSID()), "New program", ""
		beams := []Row{}
		if r.I("id") > 0 {
			title = r.S("name")
			bs, _ := applying(a.DB, spender{ws: c.WSID(), prog: r.I("id")})
			for _, b := range bs {
				name, ref := "Workspace", int64(0)
				if b.S("scope") == "program" {
					name, ref = "This program", r.I("id")
				}
				beams = append(beams, d.beam(b, ref, name, dayOf(platform.Now(), zone(set)), set.S("currency")))
			}
		}
		for _, m := range ms {
			if m.I("pos") > 0 && m.B("active") && example == "" {
				example = m.S("alias")
			}
		}
		if e := r.I("ends_at"); e > 0 {
			r["ends"] = time.Unix(e-1, 0).In(zone(set)).Format("2006-01-02")
			r["ended"] = e <= platform.Now()
		}
		return c.Render("program", Row{"Title": title, "Rec": r, "Models": ms, "Rules": rules, "Key": key, "Base": a.Cfg.BaseURL, "Example": example, "Set": set, "Beams": beams})
	}
	a.Member("GET /app/programs/add", "manager", func(c *platform.Ctx) error {
		return form(c, Row{"active": int64(1), "per_minute": int64(60)}, "")
	})
	a.Member("GET /app/programs/{id}", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_progs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return form(c, r, "")
	})
	save := func(c *platform.Ctx, id int64) error {
		name := c.F("name")
		if name == "" || len(name) > 80 {
			return platform.UserError("Name the program. Use at most 80 characters.")
		}
		per, err := whole(c.F("per_minute"), "The number of requests a minute", 60, 1, 6000)
		if err != nil {
			return err
		}
		ends := int64(0)
		if s := c.F("ends"); s != "" {
			t, err := time.ParseInLocation("2006-01-02", s, zone(d.settings(c.WSID())))
			if err != nil {
				return platform.UserError("Enter the last day as a date.")
			}
			ends = t.AddDate(0, 0, 1).Unix()
		}
		// the order field of each chosen model decides who is tried first
		type pick struct{ id, pos int64 }
		picks := []pick{}
		for _, m := range c.R.Form["models"] {
			id := Row{"n": m}.I("n")
			picks = append(picks, pick{id, Row{"n": c.F("pos" + itoa(id))}.I("n")})
		}
		if len(picks) == 0 {
			return platform.UserError("Choose at least one model. A program without models can do nothing.")
		}
		slices.SortStableFunc(picks, func(a, b pick) int { return int(min(1, max(-1, a.pos-b.pos))) })
		rec := []any{name, platform.Trunc(300, c.F("note")), d.labelsOf(c), per, c.F("fallback") == "1", c.F("texts") == "1", c.F("active") == "1", ends}
		key := ""
		if id == 0 {
			if err := d.room(c, "programs", "desk_progs", "programs"); err != nil {
				return err
			}
			key = "sy_" + platform.Token(24)
		}
		tx, err := a.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if id == 0 {
			res, err := tx.Exec("INSERT INTO desk_progs(name,note,labels,per_minute,fallback,texts,active,ends_at,workspace_id,prefix,hash,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", append(rec, c.WSID(), key[:9], platform.Hash(key), c.UID(), platform.Now())...)
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		} else {
			res, err := tx.Exec("UPDATE desk_progs SET name=?,note=?,labels=?,per_minute=?,fallback=?,texts=?,active=?,ends_at=? WHERE id=? AND workspace_id=?", append(rec, id, c.WSID())...)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return platform.ErrNotFound
			}
		}
		if _, err := tx.Exec("DELETE FROM desk_prog_models WHERE prog_id=?", id); err != nil {
			return err
		}
		for i, m := range picks {
			if _, err := tx.Exec("INSERT OR IGNORE INTO desk_prog_models(prog_id,model_id,workspace_id,pos) SELECT ?,id,workspace_id,? FROM desk_models WHERE id=? AND workspace_id=?", id, i+1, m.id, c.WSID()); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		c.Audit("program.save", name)
		if key != "" {
			r, err := a.Record("desk_progs", c.WSID(), id)
			if err != nil {
				return err
			}
			return form(c, r, key)
		}
		return c.Go("/app/programs/"+itoa(id), "Program saved.")
	}
	a.Member("POST /app/programs", "manager", func(c *platform.Ctx) error { return save(c, 0) })
	a.Member("POST /app/programs/{id}", "manager", func(c *platform.Ctx) error { return save(c, c.ID("id")) })
	a.Member("POST /app/programs/{id}/key", "manager", func(c *platform.Ctx) error {
		if _, err := a.Record("desk_progs", c.WSID(), c.ID("id")); err != nil {
			return err
		}
		key := "sy_" + platform.Token(24)
		if _, err := a.DB.Run("UPDATE desk_progs SET prefix=?,hash=? WHERE id=? AND workspace_id=?", key[:9], platform.Hash(key), c.ID("id"), c.WSID()); err != nil {
			return err
		}
		c.Audit("program.key", itoa(c.ID("id")))
		r, err := a.Record("desk_progs", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return form(c, r, key)
	})
	a.Member("POST /app/programs/{id}/delete", "manager", func(c *platform.Ctx) error {
		n, err := a.DB.Changed("DELETE FROM desk_progs WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		_, _ = a.DB.Run("DELETE FROM desk_prog_models WHERE prog_id=?", c.ID("id"))
		_, _ = a.DB.Run("DELETE FROM desk_budgets WHERE scope='program' AND ref=? AND workspace_id=?", c.ID("id"), c.WSID())
		c.Audit("program.delete", itoa(c.ID("id")))
		return c.Go("/app/programs", "Program deleted. Its key stopped working. The costs stay in the records.")
	})
}
