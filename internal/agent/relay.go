package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Limits protects a request against services that stall or never stop writing.
type Limits struct {
	First time.Duration // until the first word
	Stall time.Duration // between two pieces after that
	Total time.Duration
	Text  int // bytes of one answer
}

// Delta is one piece of a function request.
type Delta struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Piece is one part of an answer.
type Piece struct {
	Text  string
	Calls []Delta
}

// Outcome describes a finished or broken answer. It is filled in also when there is an error.
type Outcome struct {
	Started  bool // something of the answer arrived
	First    time.Duration
	Total    time.Duration
	In, Out  int64
	Reported bool // the numbers come from the service
	Finish   string
	Complete bool // the service said that the answer is finished
	Broken   int  // pieces that could not be read
	Bytes    int  // size of what arrived
	Free     bool // refused or never sent, so nothing can have been charged
}

var (
	errStall = errors.New("no progress")
	errLong  = errors.New("the answer is too long")
	errSaid  = errors.New("the service reported an error")
)

const maxTokens = 100_000_000

type usage struct {
	In  *float64 `json:"prompt_tokens"`
	Out *float64 `json:"completion_tokens"`
}

type chunk struct {
	Choices []struct {
		Delta, Message struct {
			Content json.RawMessage `json:"content"`
			Calls   []Delta         `json:"tool_calls"`
		}
		Finish string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usage          `json:"usage"`
	Error json.RawMessage `json:"error"`
}

func (o *Outcome) usage(u *usage) {
	if u == nil || u.In == nil || u.Out == nil {
		return
	}
	i, n := *u.In, *u.Out
	if i < 0 || n < 0 || i+n <= 0 || i > maxTokens || n > maxTokens || i != float64(int64(i)) || n != float64(int64(n)) {
		return
	}
	o.In, o.Out, o.Reported = int64(i), int64(n), true
}

// words reads a content value, which is a text or null.
func words(b json.RawMessage) string {
	var s string
	if len(b) == 0 || json.Unmarshal(b, &s) != nil {
		return ""
	}
	return s
}

// Relay sends body to the service and passes the answer on piece by piece. Redirects are not followed,
// so the key never travels to another address. What the service writes in an error is neither returned nor logged,
// because some services repeat the key there.
func (m Model) Relay(ctx context.Context, body map[string]any, lim Limits, emit func(Piece) error) (o Outcome, err error) {
	at, sent := time.Now(), atomic.Bool{}
	o.Free = true
	defer func() { o.Total = time.Since(at) }()
	b, err := json.Marshal(body)
	if err != nil {
		return o, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	seen := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { sent.Store(true) }})
	rq, err := http.NewRequestWithContext(seen, "POST", strings.TrimRight(m.Base, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return o, &Failure{text: "the address of the model service is not usable"}
	}
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("Accept", "text/event-stream, application/json")
	if m.Key != "" {
		rq.Header.Set("Authorization", "Bearer "+m.Key)
	}
	// the watch ends the request when nothing readable arrives; comments that only keep the line open do not count
	var mu sync.Mutex
	watch := time.AfterFunc(lim.First, func() { cancel(errStall) })
	defer watch.Stop()
	alive := func() { mu.Lock(); watch.Reset(lim.Stall); mu.Unlock() }
	fail := func(err error) error {
		if errors.Is(context.Cause(ctx), errStall) {
			slog.Warn("model service stalled", "started", o.Started)
			if o.Started {
				return &Failure{text: "the model service stopped in the middle of the answer"}
			}
			return &Failure{text: "the model service did not answer in time"}
		}
		return unreachable(err)
	}
	c := Client(m.AllowPrivate, lim.Total)
	defer c.CloseIdleConnections()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rs, err := c.Do(rq)
	if err != nil {
		o.Free = !sent.Load()
		return o, fail(err)
	}
	defer rs.Body.Close()
	if rs.StatusCode != 200 {
		slog.Warn("model service refused the request", "status", rs.StatusCode)
		if rs.StatusCode >= 300 && rs.StatusCode < 400 {
			return o, &Failure{Status: rs.StatusCode, text: "the model service sent the request to another address, which is not followed"}
		}
		return o, quiet(rs.StatusCode)
	}
	o.Free = false
	take := func(text string, calls []Delta) error {
		if text == "" && len(calls) == 0 {
			return nil
		}
		o.Bytes += len(text)
		for _, d := range calls {
			o.Bytes += len(d.Function.Name) + len(d.Function.Arguments)
		}
		if !o.Started {
			o.Started, o.First = true, time.Since(at)
		}
		if o.Bytes > lim.Text {
			return errLong
		}
		alive()
		return emit(Piece{Text: text, Calls: calls})
	}
	stop := func(err error) error {
		if errors.Is(err, errLong) {
			return &Failure{text: "the answer was longer than this server accepts and was cut off"}
		}
		return &Failure{text: "the model request was stopped", cause: context.Canceled}
	}
	if !strings.Contains(rs.Header.Get("Content-Type"), "event-stream") { // some services ignore the stream option
		raw, err := io.ReadAll(io.LimitReader(rs.Body, int64(lim.Text)*2+1<<20))
		if err != nil {
			return o, fail(err)
		}
		var x chunk
		if json.Unmarshal(raw, &x) != nil || len(x.Choices) == 0 {
			return o, unreadable()
		}
		o.usage(x.Usage)
		o.Finish, o.Complete = finish(x.Choices[0].Finish), true
		if err := take(words(x.Choices[0].Message.Content), x.Choices[0].Message.Calls); err != nil {
			return o, stop(err)
		}
		if !o.Started {
			return o, &Failure{text: "the model returned an empty answer"}
		}
		return o, nil
	}
	sc := bufio.NewScanner(io.LimitReader(rs.Body, int64(lim.Text)*20+8<<20))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		d, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		if d = strings.TrimSpace(d); d == "[DONE]" {
			o.Complete = true
			break
		}
		if d == "" {
			continue
		}
		var x chunk
		if json.Unmarshal([]byte(d), &x) != nil {
			if o.Broken++; o.Broken > 50 {
				return o, unreadable()
			}
			continue
		}
		if len(x.Error) > 0 && string(x.Error) != "null" {
			slog.Warn("model service reported an error", "started", o.Started)
			o.Free = !o.Started
			return o, &Failure{Status: 502, text: "the model service reported an error", cause: errSaid}
		}
		o.usage(x.Usage)
		if len(x.Choices) == 0 {
			continue
		}
		if f := finish(x.Choices[0].Finish); f != "" {
			o.Finish, o.Complete = f, true
		}
		if err := take(words(x.Choices[0].Delta.Content), x.Choices[0].Delta.Calls); err != nil {
			return o, stop(err)
		}
	}
	if err := sc.Err(); err != nil {
		if o.Complete && errors.Is(context.Cause(ctx), errStall) { // finished, but the line stayed open
			return o, nil
		}
		if errors.Is(err, bufio.ErrTooLong) {
			return o, &Failure{text: "the model service sent a piece that is too large to read"}
		}
		return o, fail(err)
	}
	if !o.Started {
		return o, &Failure{text: "the model returned an empty answer"}
	}
	if !o.Complete {
		return o, &Failure{text: "the model service ended the answer early"}
	}
	return o, nil
}

func finish(s string) string {
	switch s {
	case "", "stop", "length", "tool_calls", "content_filter":
		return s
	}
	return "stop"
}

// quiet describes a refusal by its number only.
func quiet(status int) *Failure {
	f := &Failure{Status: status, text: "the model service refused the request"}
	switch {
	case status == 401 || status == 403:
		f.text = "the model service refused the key"
	case status == 404:
		f.text = "the model service does not know this address or model name"
	case status == 429:
		f.text = "the model service has too many requests or no credit left"
	case status >= 500:
		f.text = "the model service has a problem at the moment"
	}
	return f
}

// Names asks the service for its list of models.
func (m Model) Names(ctx context.Context) ([]string, error) {
	rq, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(m.Base, "/")+"/models", nil)
	if err != nil {
		return nil, &Failure{text: "the address of the model service is not usable"}
	}
	if m.Key != "" {
		rq.Header.Set("Authorization", "Bearer "+m.Key)
	}
	c := Client(m.AllowPrivate, 20*time.Second)
	defer c.CloseIdleConnections()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rs, err := c.Do(rq)
	if err != nil {
		return nil, unreachable(err)
	}
	defer rs.Body.Close()
	if rs.StatusCode != 200 {
		return nil, quiet(rs.StatusCode)
	}
	var x struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(rs.Body, 4<<20)).Decode(&x) != nil {
		return nil, unreadable()
	}
	out := []string{}
	for _, d := range x.Data {
		if d.ID != "" && len(d.ID) <= 200 && len(out) < 1000 {
			out = append(out, d.ID)
		}
	}
	return out, nil
}
