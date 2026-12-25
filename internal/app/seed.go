package app

import (
	"database/sql"
	"math/rand/v2"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

type sampleAnswer struct {
	model, text string
	in, out     int64
	first, all  int64 // milliseconds
}

type sampleAsk struct {
	by, topic, text string
	hours           int64
	blind           bool
	answers         []sampleAnswer
	votes           [][3]string // person, model or "", reason
}

var samples = []sampleAsk{
	{"editor", "Signs", "Write a sign for the counter: from Monday we close at 17:00 instead of 18:00. Returns after closing go into the box by the gate.", 700, true, []sampleAnswer{
		{"Harbour Large", "**New closing time**\n\nFrom Monday we close at **17:00**.\n\nBringing something back later? Put it in the box by the gate.", 38, 34, 910, 1720},
		{"Finch Mini", "Attention customers! Please note that starting Monday our opening hours will change. We will close at 17:00 instead of 18:00. For returns after closing time, please use the return box located by the gate. Thank you for your understanding!", 38, 52, 260, 640},
		{"Slate 2", "From Monday: closing time 17:00\n\nReturns after 17:00: box by the gate", 38, 19, 540, 830}},
		[][3]string{{"owner", "Slate 2", "Can be read while walking past"}, {"manager", "Harbour Large", ""}, {"editor", "Slate 2", ""}}},
	{"owner", "Customer letters", "Explain to a customer in three sentences why we take a deposit of 150 for the mini digger and when they get it back.", 610, true, []sampleAnswer{
		{"Harbour Large", "We take a deposit of 150 for the mini digger because repairs to it are expensive and we want to settle small damage without a long exchange of letters. You get the full amount back when the digger returns on time, clean and undamaged. The refund goes to the card you paid with, usually on the day of the return.", 41, 66, 980, 2600},
		{"Finch Mini", "The deposit protects us against damage. You get it back. Please bring the digger back on time.", 41, 21, 240, 420},
		{"Slate 2", "The 150 deposit covers possible damage or a late return of the mini digger. After we have checked the machine you receive it back in full, if everything is fine. Please allow a few days for your bank.", 41, 43, 560, 1310}},
		[][3]string{{"owner", "Harbour Large", "Says how the money comes back"}, {"manager", "Harbour Large", "Friendly and complete"}, {"editor", "Slate 2", "Does not promise the same day"}}},
	{"manager", "Tables", "Make a CSV with the columns item, days, price from this note: sander 3 days 24 each, ladder 1 day 9, two drills for 2 days 12 each drill and day", 500, true, []sampleAnswer{
		{"Harbour Large", "```\nitem,days,price\nSander,3,72\nLadder,1,9\nDrill,2,24\nDrill,2,24\n```\n\nThe price is the total for each line.", 52, 44, 1040, 1980},
		{"Finch Mini", "```\nitem,days,price\nsander,3,24\nladder,1,9\ndrills,2,12\n```", 52, 29, 230, 510},
		{"Slate 2", "```\nitem,days,price\nSander,3,72\nLadder,1,9\n2 drills,2,48\n```", 52, 31, 520, 1010}},
		[][3]string{{"owner", "Harbour Large", "Two drills are two lines, and it says what the price means"}, {"manager", "Harbour Large", "Totals are right"}, {"editor", "Slate 2", ""}}},
	{"editor", "Summaries", "Summarise in two sentences for the team: Tools that come back dirty are cleaned by us for 15. Tools that come back broken are looked at within two working days. Customers pay for damage from wrong use, not for wear.", 390, true, []sampleAnswer{
		{"Harbour Large", "Dirty tools cost the customer 15 for cleaning, and broken ones are checked within two working days. Customers pay only for damage from wrong use, not for normal wear.", 63, 37, 930, 1810},
		{"Finch Mini", "We clean dirty tools for 15 and check broken ones within two working days. Customers pay for wrong use, not for wear.", 63, 27, 250, 520},
		{"Cellar 7", "Tools should be returned clean and in working order. If they are broken, the customer has to pay for the damage within two working days.", 63, 31, 1480, 4900}},
		[][3]string{{"owner", "Finch Mini", "Short and nothing is missing"}, {"manager", "Finch Mini", ""}, {"editor", "Harbour Large", ""}}},
	{"owner", "Tables", "Which spreadsheet formula gives the days between the date in B2 and the return date in C2, and 0 when the tool came back early?", 280, true, []sampleAnswer{
		{"Harbour Large", "`=MAX(0, C2-B2)`\n\nFormat the cell as a number, otherwise it may show a date.", 44, 26, 890, 1490},
		{"Finch Mini", "Use `=C2-B2` to get the number of days.", 44, 13, 220, 330},
		{"Slate 2", "`=MAX(0;C2-B2)`", 44, 9, 530, 690}},
		[][3]string{{"owner", "Harbour Large", "Works, with the hint about the format"}, {"manager", "Harbour Large", ""}, {"editor", "Harbour Large", "The semicolon in the other one fails on my machine"}}},
	{"manager", "Signs", "One headline for the spring offer: every garden tool for the price of one day, the whole weekend.", 160, true, []sampleAnswer{
		{"Harbour Large", "Take it Friday, bring it back Monday, pay one day.", 31, 13, 950, 1260},
		{"Finch Mini", "Spring Into Savings With Our Amazing Weekend Garden Tool Deal!", 31, 14, 240, 360},
		{"Cellar 7", "Garden tools: one weekend, one day's price", 31, 12, 1390, 2700}},
		[][3]string{{"owner", "Harbour Large", "You see at once how it works"}, {"manager", "Cellar 7", ""}, {"editor", "", "I would write it differently"}}},
	{"owner", "Customer letters", "A customer brought the floor sander back two days late and is angry about the extra 36 for each day. Write a short reply. The charge stays, but offer 10 percent off the next hire.", 30, true, []sampleAnswer{
		{"Harbour Large", "Dear customer,\n\nI understand that the extra charge was an unpleasant surprise. The sander was booked again for the day after your hire, so we had to rent a second one. That is what the 36 for each late day pays for, **72 in total**.\n\nThe charge stays, but I would like you to come back: your next hire is **10 percent cheaper**. Just mention this message at the counter.\n\nKind regards", 58, 96, 1120, 3480},
		{"Finch Mini", "Hello,\n\nthanks for your message. We are sorry that you are unhappy. Late returns cost 36 for each day, as written in the hire agreement. As a thank you for your patience, you get 10 percent off your next hire.\n\nBest wishes", 58, 55, 270, 790},
		{"Slate 2", "Dear customer,\n\nthe sander came back two days after the agreed date. For this we charge 36 a day, 72 in total. This charge cannot be removed.\n\nWe would be glad to see you again and offer 10 percent off your next hire.\n\nKind regards", 58, 61, 610, 1740}},
		[][3]string{{"owner", "Slate 2", "Names the total and invents no reason"}, {"manager", "Harbour Large", "Warmest tone"}, {"editor", "Slate 2", "The story about a second sander is made up"}}},
	{"editor", "Customer letters", "Answer this review with two stars: “Good tools, but I waited 25 minutes at the counter on Saturday.” At most 60 words.", 4, true, []sampleAnswer{
		{"Harbour Large", "Thank you for the honest words, and for the kind ones about our tools. 25 minutes is too long. Saturdays between nine and eleven are our busiest hours. If you book the day before, your tools are ready at the side door and you walk past the queue. We hope to do better next time.", 49, 62, 1010, 2310},
		{"Slate 2", "We are sorry that you had to wait 25 minutes. On Saturday mornings many people come at once. You can order by phone the day before, then everything is ready. Thank you for the praise for our tools.", 49, 45, 590, 1390}}, nil},
}

// Seed fills the demo workspace. Names, prices and answers are invented, and no model is asked.
func Seed(a *platform.App, ws, owner int64) error {
	d := newDesk(a)
	db, now := a.DB, platform.Now()
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		return err
	}
	people, names := map[string]int64{"owner": owner}, map[string]string{"owner": "Olivia Owner", "manager": "Mahin Manager", "editor": "Elena Editor"}
	for _, r := range []string{"manager", "editor"} {
		people[r] = db.Int("SELECT user_id FROM members WHERE workspace_id=? AND role=?", ws, r)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	add := func(q string, args ...any) int64 {
		if err != nil {
			return 0
		}
		var res sql.Result
		if res, err = tx.Exec(q, args...); err != nil {
			return 0
		}
		id, _ := res.LastInsertId()
		return id
	}
	const day = 86400
	add("INSERT INTO desk_settings(workspace_id,currency,tz,keep_days,texts) VALUES(?,'USD','Europe/London',90,1) ON CONFLICT(workspace_id) DO UPDATE SET tz=excluded.tz", ws)
	hosted := add("INSERT INTO desk_conns(workspace_id,name,base,secret,secret_at,created_at) VALUES(?,?,?,'',0,?)", ws, "Sample provider", "https://models.example.invalid/v1", now-60*day)
	own := add("INSERT INTO desk_conns(workspace_id,name,base,secret,secret_at,created_at) VALUES(?,?,?,'',0,?)", ws, "Our machine in the cellar", "http://cellar.example.invalid:8000/v1", now-60*day)
	type model struct {
		id   int64
		conn string
	}
	ms := map[string]model{}
	for _, m := range []struct {
		conn                      int64
		name, alias, remote, note string
		context, out              int64
	}{{hosted, "Harbour Large", "harbour-large", "sample/harbour-large", "Invented. For letters that go out", 128000, 2000}, {hosted, "Finch Mini", "finch-mini", "sample/finch-mini", "Invented. Fast and cheap", 64000, 1000}, {hosted, "Slate 2", "slate-2", "sample/slate-2", "Invented", 128000, 1500}, {own, "Cellar 7", "cellar-7", "cellar-7", "Invented. Runs in our own house, may see customer data", 16000, 1000}} {
		c := "Sample provider"
		if m.conn == own {
			c = "Our machine in the cellar"
		}
		ms[m.name] = model{add("INSERT INTO desk_models(workspace_id,conn_id,name,alias,remote,note,context,max_out,created_at) VALUES(?,?,?,?,?,?,?,?,?)", ws, m.conn, m.name, m.alias, m.remote, m.note, m.context, m.out, now-60*day), c}
	}
	price := func(m string, in, out int64, cur string, rate, from int64) {
		add("INSERT INTO desk_prices(workspace_id,model_id,currency,in_price,out_price,rate,valid_from,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?)", ws, ms[m].id, cur, in, out, rate, from, people["manager"], from)
	}
	price("Harbour Large", 4_000_000, 16_000_000, "USD", 1_000_000, now-60*day)
	price("Harbour Large", 3_000_000, 12_000_000, "USD", 1_000_000, now-12*day)
	price("Finch Mini", 200_000, 800_000, "USD", 1_000_000, now-60*day)
	price("Slate 2", 900_000, 3_600_000, "EUR", 1_100_000, now-60*day)
	price("Cellar 7", 0, 0, "USD", 1_000_000, now-60*day)
	prog := func(name, note, key string, fallback bool, models ...string) int64 {
		id := add("INSERT INTO desk_progs(workspace_id,name,note,prefix,hash,fallback,per_minute,created_by,created_at,last_used) VALUES(?,?,?,?,?,?,60,?,?,?)", ws, name, note, key, platform.Hash(platform.Token(24)), fallback, people["manager"], now-50*day, now-1500)
		for i, m := range models {
			add("INSERT INTO desk_prog_models(prog_id,model_id,workspace_id,pos) VALUES(?,?,?,?)", id, ms[m].id, ws, i+1)
		}
		return id
	}
	web := prog("Website helper", "Answers questions about opening hours and prices", "sy_5c1e07", true, "Finch Mini", "Slate 2")
	inv := prog("Invoice reader", "Turns supplier invoices into table rows at night", "sy_a90d44", false, "Slate 2")
	call := func(who string, prg int64, m string, in, out, first, all, at int64, status, note string) int64 {
		uid, source, name := people[who], "desk", names[who]
		if prg > 0 {
			uid, source, name = 0, "program", who
		}
		if err != nil {
			return 0
		}
		p, e := priceAt(tx, ms[m].id, at)
		if e != nil {
			err = e
			return 0
		}
		own, book := costOf(in, out, p.I("in_price"), p.I("out_price"), p.I("rate"))
		return add("INSERT INTO desk_calls(workspace_id,source,user_id,prog_id,who,model_id,model,conn,price_id,status,note,tokens_in,tokens_out,counted,currency,cost,book,first_ms,total_ms,sample,day,started_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)", ws, source, uid, prg, name, ms[m].id, m, ms[m].conn, p.I("id"), status, note, in, out, map[bool]string{true: "reported", false: "estimate"}[status == "done"], p.S("currency"), own, book, first, all, dayOf(at, loc), at)
	}
	// 34 days of invented traffic; the generator always gives the same numbers
	r := rand.New(rand.NewPCG(7, 11))
	for d := int64(33); d >= 0; d-- {
		night := time.Unix(now-d*day, 0).In(loc)
		start := time.Date(night.Year(), night.Month(), night.Day(), 0, 0, 0, 0, loc).Unix()
		busy := 10 + r.IntN(8)
		if w := night.Weekday(); w == time.Sunday {
			busy = 2
		} else if w == time.Saturday {
			busy = 20
		}
		put := func(who string, prg int64, m string, in, out, first, at int64) {
			if at > now-600 {
				return
			}
			status, note, all := "done", "", first+out*(6+r.Int64N(6))
			if r.IntN(60) == 0 {
				status, note, out = "failed", "The model service ended the answer early.", out/3
			}
			call(who, prg, m, in, out, first, all, at, status, note)
		}
		for range busy {
			put("Website helper", web, "Finch Mini", 900+r.Int64N(1400), 90+r.Int64N(260), 180+r.Int64N(220), start+8*3600+r.Int64N(11*3600))
		}
		for range busy / 3 {
			put([]string{"owner", "manager", "editor", "editor"}[r.IntN(4)], 0, []string{"Harbour Large", "Harbour Large", "Slate 2", "Finch Mini", "Cellar 7"}[r.IntN(5)], 1500+r.Int64N(9000), 300+r.Int64N(1100), 400+r.Int64N(900), start+8*3600+r.Int64N(9*3600))
		}
		for range 4 + r.IntN(5) {
			put("Invoice reader", inv, "Slate 2", 5000+r.Int64N(16000), 500+r.Int64N(900), 500+r.Int64N(500), start+2*3600+r.Int64N(1800))
		}
	}
	for _, s := range samples {
		at := now - s.hours*3600
		ask := add("INSERT INTO desk_asks(workspace_id,user_id,title,topic,kind,blind,shared,sample,created_at,updated_at) VALUES(?,?,?,?,'models',?,1,1,?,?)", ws, people[s.by], titleOf(s.text), s.topic, s.blind, at, at+60)
		turn := add("INSERT INTO desk_turns(ask_id,workspace_id,n,prompt,created_at) VALUES(?,?,1,?,?)", ask, ws, s.text, at)
		seats := map[string]int64{"": 0}
		for i, x := range s.answers {
			seats[x.model] = add("INSERT INTO desk_seats(ask_id,workspace_id,letter,model_id,model) VALUES(?,?,?,?,?)", ask, ws, letters[i:i+1], ms[x.model].id, x.model)
			c := call(s.by, 0, x.model, x.in, x.out, x.first, x.all, at, "done", "")
			add("INSERT INTO desk_answers(ask_id,workspace_id,turn_id,seat_id,call_id,body,status,created_at) VALUES(?,?,?,?,?,?,'done',?)", ask, ws, turn, seats[x.model], c, x.text, at)
		}
		for i, v := range s.votes {
			add("INSERT INTO desk_votes(workspace_id,ask_id,turn_id,user_id,seat_id,reason,blind,created_at) VALUES(?,?,?,?,?,?,1,?)", ws, ask, turn, people[v[0]], seats[v[1]], v[2], at+int64(i+1)*1800)
		}
	}
	for _, b := range []struct {
		scope, period string
		ref, amount   int64
		hard          bool
	}{{"workspace", "month", 0, 10 * one, true}, {"person", "day", 0, one / 2, true}, {"program", "month", web, one * 3 / 10, true}} {
		add("INSERT INTO desk_budgets(workspace_id,scope,ref,period,amount,warn,hard,created_at) VALUES(?,?,?,?,?,80,?,?)", ws, b.scope, b.ref, b.period, b.amount, b.hard, now-40*day)
	}
	rule := func(name, finds, words, act string, models ...string) {
		id := add("INSERT INTO desk_rules(workspace_id,name,finds,words,act,created_at) VALUES(?,?,?,?,?,?)", ws, name, finds, words, act, now-45*day)
		for _, m := range models {
			add("INSERT INTO desk_rule_models(rule_id,model_id,workspace_id) VALUES(?,?,?)", id, ms[m].id, ws)
		}
	}
	rule("Customer data", "email,phone,card", "", "stop", "Cellar 7")
	rule("Purchase of the yard next door", "words", "Millbrook yard\nProject Heron", "warn", "Cellar 7", "Harbour Large")
	for _, q := range [][5]string{
		{"Reply to a late return", "Customer letters", samples[6].text, "Answer as the shop, politely and briefly.", "The sum of 72. No excuses and no invented reasons."},
		{"Note to CSV", "Tables", samples[2].text, "Answer with the CSV only.", "Four lines or three, but the totals must add up to 129."},
		{"Counter sign", "Signs", samples[0].text, "", "Can be read from two metres away."},
		{"Policy for the team", "Summaries", samples[3].text, "", "Wear is not paid by the customer. This is the part that gets lost."},
	} {
		add("INSERT INTO questions(workspace_id,created_by,created_at,updated_at,title,topic,question,frame,look_for) VALUES(?,?,?,?,?,?,?,?,?)", ws, people["editor"], now-20*day, now-20*day, q[0], q[1], q[2], q[3], q[4])
	}
	for _, k := range []struct {
		ask, answer   int
		title, reason string
		by            string
	}{{4, 0, "Days late as a formula", "Never gives a negative number, and the hint about the format saves a question.", "owner"}, {0, 2, "Sign for the new closing time", "Twelve words. People read it while they walk past.", "manager"}, {6, 2, "Reply to a late return", "Names the total, keeps the charge and invents no reason.", "editor"}} {
		s := samples[k.ask]
		add("INSERT INTO kept(workspace_id,created_by,created_at,updated_at,title,topic,model,reason,question,answer) VALUES(?,?,?,?,?,?,?,?,?,?)", ws, people[k.by], now-s.hours*3600+7200, now-s.hours*3600+7200, k.title, s.topic, s.answers[k.answer].model, k.reason, s.text, s.answers[k.answer].text)
	}
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return d.rebuild(ws, loc)
}
