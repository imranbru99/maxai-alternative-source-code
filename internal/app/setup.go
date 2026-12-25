package app

import (
	"context"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/agent"
	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// Row is one database record.
type Row = platform.Row

const schema = `
CREATE TABLE IF NOT EXISTS desk_settings(workspace_id INTEGER PRIMARY KEY, currency TEXT NOT NULL DEFAULT 'USD', tz TEXT NOT NULL DEFAULT 'UTC', keep_days INTEGER NOT NULL DEFAULT 90, texts INTEGER NOT NULL DEFAULT 1);
CREATE TABLE IF NOT EXISTS desk_conns(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, base TEXT NOT NULL, secret TEXT NOT NULL DEFAULT '', secret_at INTEGER NOT NULL DEFAULT 0, active INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS desk_models(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, conn_id INTEGER NOT NULL, name TEXT NOT NULL, alias TEXT NOT NULL, remote TEXT NOT NULL, context INTEGER NOT NULL DEFAULT 0, max_out INTEGER NOT NULL DEFAULT 1024, cap_field TEXT NOT NULL DEFAULT 'max_tokens', ask_usage INTEGER NOT NULL DEFAULT 1, note TEXT NOT NULL DEFAULT '', active INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, UNIQUE(workspace_id,alias));
CREATE TABLE IF NOT EXISTS desk_prices(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, model_id INTEGER NOT NULL, currency TEXT NOT NULL, in_price INTEGER NOT NULL, out_price INTEGER NOT NULL, rate INTEGER NOT NULL, valid_from INTEGER NOT NULL, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_desk_prices ON desk_prices(model_id,valid_from);
CREATE TABLE IF NOT EXISTS desk_budgets(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, scope TEXT NOT NULL, ref INTEGER NOT NULL DEFAULT 0, period TEXT NOT NULL, amount INTEGER NOT NULL, warn INTEGER NOT NULL DEFAULT 80, hard INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS desk_tally(workspace_id INTEGER NOT NULL, scope TEXT NOT NULL, ref INTEGER NOT NULL, period TEXT NOT NULL, spent INTEGER NOT NULL DEFAULT 0, held INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(workspace_id,scope,ref,period));
CREATE TABLE IF NOT EXISTS desk_told(budget_id INTEGER NOT NULL, ref INTEGER NOT NULL, period TEXT NOT NULL, kind TEXT NOT NULL, PRIMARY KEY(budget_id,ref,period,kind));
CREATE TABLE IF NOT EXISTS desk_rules(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, finds TEXT NOT NULL DEFAULT '', words TEXT NOT NULL DEFAULT '', act TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS desk_rule_models(rule_id INTEGER NOT NULL, model_id INTEGER NOT NULL, workspace_id INTEGER NOT NULL, PRIMARY KEY(rule_id,model_id));
CREATE TABLE IF NOT EXISTS desk_progs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', prefix TEXT NOT NULL DEFAULT '', hash TEXT NOT NULL UNIQUE, labels TEXT NOT NULL DEFAULT '', per_minute INTEGER NOT NULL DEFAULT 60, fallback INTEGER NOT NULL DEFAULT 0, texts INTEGER NOT NULL DEFAULT 0, active INTEGER NOT NULL DEFAULT 1, ends_at INTEGER NOT NULL DEFAULT 0, last_used INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS desk_prog_models(prog_id INTEGER NOT NULL, model_id INTEGER NOT NULL, workspace_id INTEGER NOT NULL, pos INTEGER NOT NULL, PRIMARY KEY(prog_id,model_id));
CREATE TABLE IF NOT EXISTS desk_calls(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, source TEXT NOT NULL, user_id INTEGER NOT NULL DEFAULT 0, prog_id INTEGER NOT NULL DEFAULT 0, who TEXT NOT NULL, model_id INTEGER NOT NULL, model TEXT NOT NULL, conn TEXT NOT NULL, price_id INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', tokens_in INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0, counted TEXT NOT NULL DEFAULT '', currency TEXT NOT NULL DEFAULT '', cost INTEGER NOT NULL DEFAULT 0, book INTEGER NOT NULL DEFAULT 0, hold INTEGER NOT NULL DEFAULT 0, first_ms INTEGER NOT NULL DEFAULT 0, total_ms INTEGER NOT NULL DEFAULT 0, finds TEXT NOT NULL DEFAULT '', attempt INTEGER NOT NULL DEFAULT 1, sample INTEGER NOT NULL DEFAULT 0, day TEXT NOT NULL, started_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_desk_calls ON desk_calls(workspace_id,day);
CREATE INDEX IF NOT EXISTS ix_desk_calls_open ON desk_calls(status) WHERE status='open';
CREATE TABLE IF NOT EXISTS desk_texts(call_id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, question TEXT NOT NULL, answer TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS desk_asks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL, title TEXT NOT NULL, topic TEXT NOT NULL DEFAULT '', system TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, blind INTEGER NOT NULL DEFAULT 0, shared INTEGER NOT NULL DEFAULT 0, labels TEXT NOT NULL DEFAULT '', erased INTEGER NOT NULL DEFAULT 0, sample INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_desk_asks ON desk_asks(workspace_id,updated_at);
CREATE TABLE IF NOT EXISTS desk_seats(id INTEGER PRIMARY KEY AUTOINCREMENT, ask_id INTEGER NOT NULL, workspace_id INTEGER NOT NULL, letter TEXT NOT NULL, model_id INTEGER NOT NULL DEFAULT 0, model TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS desk_turns(id INTEGER PRIMARY KEY AUTOINCREMENT, ask_id INTEGER NOT NULL, workspace_id INTEGER NOT NULL, n INTEGER NOT NULL, prompt TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS desk_answers(id INTEGER PRIMARY KEY AUTOINCREMENT, ask_id INTEGER NOT NULL, workspace_id INTEGER NOT NULL, turn_id INTEGER NOT NULL, seat_id INTEGER NOT NULL, call_id INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_desk_answers ON desk_answers(ask_id);
CREATE TABLE IF NOT EXISTS desk_votes(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, ask_id INTEGER NOT NULL, turn_id INTEGER NOT NULL, user_id INTEGER NOT NULL, seat_id INTEGER NOT NULL, reason TEXT NOT NULL DEFAULT '', blind INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(turn_id,user_id));
CREATE TABLE IF NOT EXISTS desk_opened(ask_id INTEGER NOT NULL, user_id INTEGER NOT NULL, workspace_id INTEGER NOT NULL, PRIMARY KEY(ask_id,user_id));
`

type desk struct {
	a      *platform.App
	lim    agent.Limits
	ledger sync.Mutex // one money decision at a time
	mu     sync.Mutex
	jobs   map[int64]*job    // answers being written, by answer id
	brief  map[string]passed // texts that a workspace does not want on disk
}

type passed struct {
	text string
	till time.Time
}

const briefly = time.Hour

func seconds(name string, def int) time.Duration {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 && n <= 3600 {
		def = n
	}
	return time.Duration(def) * time.Second
}

func newDesk(a *platform.App) *desk {
	return &desk{a: a, jobs: map[int64]*job{}, brief: map[string]passed{}, lim: agent.Limits{First: seconds("ANSWER_FIRST_SECONDS", 120), Stall: seconds("ANSWER_STALL_SECONDS", 45), Total: seconds("ANSWER_TOTAL_SECONDS", 900), Text: 400_000}}
}

// Setup adds the product to the server.
func Setup(ctx context.Context, a *platform.App) error {
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	d := newDesk(a)
	if err := d.recover(); err != nil {
		return err
	}
	for _, rs := range d.modules() {
		if err := a.AddResource(rs); err != nil {
			return err
		}
	}
	a.Dashboard = d.home
	a.Starter = func(ws, _ int64) error { d.settings(ws); return nil }
	d.catalogRoutes()
	d.budgetRoutes()
	d.ruleRoutes()
	d.askRoutes()
	d.programRoutes()
	d.reportRoutes()
	d.settingRoutes()
	a.Every(ctx, 10*time.Minute, func(context.Context) { d.sweep() })
	return nil
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// settings returns the choices of a workspace and creates them when they are missing.
func (d *desk) settings(ws int64) Row {
	r, _ := d.a.DB.One("SELECT * FROM desk_settings WHERE workspace_id=?", ws)
	if r == nil {
		_, _ = d.a.DB.Run("INSERT OR IGNORE INTO desk_settings(workspace_id) VALUES(?)", ws)
		r, _ = d.a.DB.One("SELECT * FROM desk_settings WHERE workspace_id=?", ws)
	}
	if r == nil {
		r = Row{"workspace_id": ws, "currency": "USD", "tz": "UTC", "keep_days": int64(90), "texts": int64(1)}
	}
	return r
}

func zone(s Row) *time.Location {
	l, err := time.LoadLocation(s.S("tz"))
	if err != nil {
		return time.UTC
	}
	return l
}

func dayOf(t int64, l *time.Location) string { return time.Unix(t, 0).In(l).Format("2006-01-02") }

// keepBriefly holds a text in memory for an hour, for workspaces that log numbers only.
func (d *desk) keepBriefly(key, text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for k, v := range d.brief {
		if now.After(v.till) {
			delete(d.brief, k)
		}
	}
	d.brief[key] = passed{text, now.Add(briefly)}
}

func (d *desk) text(key, stored string) string {
	if stored != "" {
		return stored
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.brief[key]; ok && time.Now().Before(v.till) {
		return v.text
	}
	return ""
}

func (d *desk) forget(key string) { d.mu.Lock(); delete(d.brief, key); d.mu.Unlock() }

// sweep removes texts that are older than their workspace wants to keep them. Numbers stay.
func (d *desk) sweep() {
	d.mu.Lock()
	for k, v := range d.brief {
		if time.Now().After(v.till) {
			delete(d.brief, k)
		}
	}
	d.mu.Unlock()
	rs, _ := d.a.DB.All("SELECT * FROM desk_settings WHERE keep_days>0")
	n := int64(0)
	for _, r := range rs {
		n += d.eraseTexts(r.I("workspace_id"), platform.Now()-r.I("keep_days")*86400)
	}
	if n > 0 {
		d.flush()
	}
}

// eraseTexts empties questions, answers and program texts that were last used before a time.
func (d *desk) eraseTexts(ws, before int64) int64 {
	db, n := d.a.DB, int64(0)
	run := func(q string, args ...any) {
		if c, err := db.Changed(q, args...); err == nil {
			n += c
		}
	}
	old := "(SELECT id FROM desk_asks WHERE workspace_id=?1 AND updated_at<?2 AND NOT EXISTS(SELECT 1 FROM desk_answers x WHERE x.ask_id=desk_asks.id AND x.status='open'))"
	run("UPDATE desk_answers SET body='' WHERE body<>'' AND workspace_id=?1 AND ask_id IN "+old, ws, before)
	run("UPDATE desk_turns SET prompt='' WHERE prompt<>'' AND workspace_id=?1 AND ask_id IN "+old, ws, before)
	run("UPDATE desk_votes SET reason='' WHERE reason<>'' AND workspace_id=?1 AND ask_id IN "+old, ws, before)
	run("UPDATE desk_asks SET title='Question without its text',system='',erased=1 WHERE erased=0 AND id IN "+old, ws, before)
	run("DELETE FROM desk_texts WHERE workspace_id=?1 AND created_at<?2", ws, before)
	return n
}

// flush moves deleted texts out of the write-ahead file as well.
func (d *desk) flush() {
	for range 5 {
		r, err := d.a.DB.One("PRAGMA wal_checkpoint(TRUNCATE)")
		if err == nil && r.I("busy") == 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}
