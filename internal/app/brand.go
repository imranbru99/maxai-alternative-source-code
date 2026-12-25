// Package app contains the product: connections, prices, side by side answers, judgements, budgets, data rules,
// the address for programs, and cost reports.
package app

import "github.com/imranbru99/maxai-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Steelyard", Tagline: "Weigh the answers, hold the budget",
	Description: "Steelyard is a model desk for teams. Ask several connected models the same question, judge the answers without seeing the names, and keep the spending under limits that hold. It runs on your own server.",
	Repo:        "https://github.com/imranbru99/maxai-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "layers", Title: "Two to four answers at once", Text: "One question goes to the models you pick. The answers appear next to each other while they are written, each with the time to its first word, its tokens and its cost."},
		{Icon: "check", Title: "Judge without names", Text: "Hide which model wrote what, choose the best answer, then see the names. The order is shuffled and the figures stay hidden until you have decided."},
		{Icon: "chart", Title: "Your own score table", Text: "Judgements of the team add up to a table with the number of cases and a range. Below ten cases it says that this is too few."},
		{Icon: "card", Title: "Budgets that hold", Text: "Limits for the workspace, a person or a program, by day and month. The most a request can cost is set aside before it is sent, so fifty requests at once cannot spend the same money."},
		{Icon: "plug", Title: "One address for your programs", Text: "Programs use the common chat completions form with a key of their own: allowed models, budget, log, streaming, and a second model when the first one does not answer."},
		{Icon: "shield", Title: "Rules for sensitive text", Text: "Say which models may receive customer data. A simple check looks for e-mail addresses, phone numbers, card numbers and your own words, and warns or stops."},
		{Icon: "clock", Title: "Prices with a start date", Text: "You enter the prices. A new price counts from its day on, and what was recorded before does not change."},
		{Icon: "file", Title: "Cost reports", Text: "By person, model, program and day, on the page and as CSV with exact amounts. Tokens that were estimated are counted separately."},
		{Icon: "book", Title: "A library of good answers", Text: "Keep the winner together with the question and the reason, so that the next person can start from it."},
	},
	FAQ: []platform.QA{
		{Q: "Which models can I connect?", A: "Any service with an OpenAI-compatible chat completions address: hosted ones with a key, and servers on your own machines such as vLLM, llama.cpp or Ollama when the operator allows private addresses. Steelyard comes without models, keys and prices."},
		{Q: "What works without a connected model?", A: "Pasting answers and judging them, the score table, saved questions, the library, prices, budgets, data rules and reports. Only asking a model needs a connection, and the page says what is missing."},
		{Q: "How exact are the costs?", A: "Amounts are whole numbers of billionths, never floating point. Each call is worked out exactly and rounded up once to the next billionth. The prices are the ones you enter, and tokens come from the service. When it reports none, they are estimated and marked. Your provider's invoice is what counts: discounts for cached input, taxes and fees are not included."},
		{Q: "Can a budget be exceeded?", A: "Before a request leaves, the largest possible cost is set aside: every byte of the text counts as one token, plus the longest answer you allow. If that does not fit, the request is not sent. The one way past it is a service that writes or bills more than it was asked for. Such a call is recorded in full."},
		{Q: "What happens when an answer breaks off?", A: "What arrived is kept and marked. The cost uses the numbers of the service if it sent them, or an estimate. When the server itself stops during a call, the amount that was set aside is counted, because nobody knows the real one."},
		{Q: "Who can read my questions?", A: "Only you, until you share one with the workspace. Managers see the numbers of every call but not the text. Texts of programs are stored only if a manager switches that on. Whoever runs the server can reach the database."},
		{Q: "Can I log numbers only?", A: "Yes. Then questions and answers stay in memory for one hour and never reach the database. Otherwise you choose after how many days texts are deleted. Numbers, judgements and the library stay."},
		{Q: "Does the check find all personal data?", A: "No. It looks for patterns: e-mail addresses, phone numbers, card numbers and the words on your list. It misses names, addresses and anything written unusually. That is why people can also mark a question by hand."},
		{Q: "Who can see the key of a provider?", A: "Nobody, after it is saved. It is stored encrypted, and managers can only replace or remove it. If the address of a connection changes, the key is deleted so that it cannot be sent somewhere else."},
		{Q: "Is this MaxAI?", A: "No. Steelyard is an independent project with its own code. It has no browser extension and no connection to the makers of MaxAI."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Letter scale", Blurb: "For trying it with a few people.", Limits: map[string]int64{"calls": 500, "models": 4, "programs": 1, "seats": 3}, Perks: []string{"500 model calls a month", "4 models", "1 program", "3 seats", "Budgets, rules and reports"}},
		{Key: "team", Name: "Counter scale", Blurb: "For a team that uses models every day.", Price: 2400, Limits: map[string]int64{"calls": 25000, "models": 30, "programs": 20, "seats": 25}, Perks: []string{"25,000 model calls a month", "30 models", "20 programs", "25 seats", "Everything in Letter scale"}},
		{Key: "org", Name: "Weighbridge", Blurb: "For organisations with many programs.", Price: 9900, Limits: map[string]int64{"calls": -1, "models": -1, "programs": -1, "seats": -1}, Perks: []string{"Unlimited model calls", "Unlimited models", "Unlimited programs", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/ask", Label: "Ask side by side", Icon: "layers", Min: "editor"}, {Href: "/app/asks", Label: "Questions", Icon: "chat", Min: "viewer"}, {Href: "/app/scores", Label: "Scores", Icon: "chart", Min: "viewer"}, {Href: "/app/kept", Label: "Library", Icon: "book", Min: "viewer"}, {Href: "/app/questions", Label: "Saved questions", Icon: "list", Min: "viewer"},
		{Href: "/app/report", Label: "Costs", Icon: "card", Min: "viewer"}, {Href: "/app/calls", Label: "Call log", Icon: "clock", Min: "viewer"}, {Href: "/app/budgets", Label: "Budgets", Icon: "bolt", Min: "manager"}, {Href: "/app/programs", Label: "Programs", Icon: "code", Min: "manager"}, {Href: "/app/models", Label: "Models and prices", Icon: "cpu", Min: "viewer"}, {Href: "/app/rules", Label: "Data rules", Icon: "shield", Min: "viewer"}, {Href: "/app/desk", Label: "Money, time, texts", Icon: "gear", Min: "manager"},
	},
	Metrics: map[string]string{"calls": "model calls"},
	Post: platform.Post{Title: "Judge the answer before the name", Summary: "A fair comparison of language models takes ten questions and half an hour.",
		Body: "Put the answers of two models side by side and most people choose the one with the famous name. Hide the names, and the choice often changes.\n\nTake ten questions from last week, real ones with their awkward details. Let two or three colleagues mark the better answer without knowing where it comes from. Only then look at the names and at the price of each answer.\n\nIf the cheaper model wins half of the time, it is good enough for that kind of work. Steelyard can hide the names while you judge and keeps a score table for your own questions. It does not tell you which model is best, because that depends on what you ask."},
	About:     []string{"A steelyard is an old kind of balance. A small weight slides along a marked beam until it holds up something much heavier. It needs no second pan and no trust in the seller, only a scale that everybody can read.", "This project does the same for language models. Which one is good enough for your letters, your summaries, your tables? A public ranking cannot tell you. Your own team can, if it compares answers without knowing where they come from, and if the price stands next to them.", "Steelyard makes no recommendation. It has no list of the best models and no prices of its own. It keeps the comparison fair, the counting exact and the budget closed."},
	DocsIntro: "Two kinds of keys exist. API keys belong to a person and work with the modules below. Program keys belong to a program and only reach models.",
}

// modules are the parts with a list, a form, CSV export and an API.
func (d *desk) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "questions", Title: "Saved questions", Singular: "question", Desc: "Typical tasks of your team, ready to ask again. The same question every time makes answers comparable.", Order: "title COLLATE NOCASE,id",
			Fields: []platform.Field{{Name: "title", Label: "Title", Type: "text", Required: true, List: true}, {Name: "topic", Label: "Topic", Type: "text", List: true, Help: "Scores can be shown for one topic, for example “Customer letters”."}, {Name: "question", Label: "Question", Type: "textarea", Required: true}, {Name: "frame", Label: "Instruction", Type: "textarea", Help: "Optional. Goes to every model before the question, for example how long an answer should be."}, {Name: "look_for", Label: "What a good answer has", Type: "textarea", Help: "Optional. For the people who judge. It is not sent to a model."}},
			Show: func(c *platform.Ctx, r Row) error {
				return c.Render("question", Row{"Title": r.S("title"), "Rec": r, "Write": c.Can("editor")})
			}},
		{Key: "kept", Title: "Library", Singular: "answer", Desc: "Answers that were worth keeping, with the reason.", Order: "id DESC",
			Fields: []platform.Field{{Name: "title", Label: "Title", Type: "text", Required: true, List: true}, {Name: "topic", Label: "Topic", Type: "text", List: true}, {Name: "model", Label: "Written by", Type: "text", List: true, Help: "The model, or where the answer came from."}, {Name: "reason", Label: "Why it was kept", Type: "textarea", Required: true, List: true}, {Name: "question", Label: "Question", Type: "textarea"}, {Name: "answer", Label: "Answer", Type: "textarea", Required: true}},
			Show: func(c *platform.Ctx, r Row) error {
				return c.Render("kept", Row{"Title": r.S("title"), "Rec": r, "Write": c.Can("editor")})
			}},
	}
}

// home is the first page of the panel.
func (d *desk) home(c *platform.Ctx) (string, Row, error) {
	db, ws, set := d.a.DB, c.WSID(), d.settings(c.WSID())
	day := dayOf(platform.Now(), zone(set))
	who, ref := "person", c.UID()
	if c.Can("manager") {
		who, ref = "workspace", 0
	}
	spent := func(period string) string {
		return amount(db.Int("SELECT spent FROM desk_tally WHERE workspace_id=? AND scope=? AND ref=? AND period=?", ws, who, ref, period), set.S("currency"))
	}
	count := func(q string) int64 { return db.Int("SELECT COUNT(*) FROM "+q+" WHERE workspace_id=?", ws) }
	conns, models := count("desk_conns"), count("desk_models")
	unpriced := db.Int("SELECT COUNT(*) FROM desk_models m WHERE m.workspace_id=? AND m.active=1 AND NOT EXISTS(SELECT 1 FROM desk_prices p WHERE p.model_id=m.id AND p.valid_from<=?)", ws, platform.Now())
	steps := []Row{}
	if c.Can("manager") {
		steps = []Row{{"done": conns > 0, "t": "Connect a model service", "h": "/app/connect"}, {"done": models > 1, "t": "Add two or more models", "h": "/app/models"}, {"done": models > 0 && unpriced == 0, "t": "Enter a price for each model", "h": "/app/models"}, {"done": count("desk_budgets") > 0, "t": "Set a first budget", "h": "/app/budgets"}}
	}
	left := 0
	for _, s := range steps {
		if !s.B("done") {
			left++
		}
	}
	recent, err := db.All("SELECT q.id,q.title,q.topic,q.user_id,q.updated_at,u.name AS who,(SELECT COUNT(*) FROM desk_votes v WHERE v.ask_id=q.id) AS votes FROM desk_asks q LEFT JOIN users u ON u.id=q.user_id WHERE q.workspace_id=? AND (q.user_id=? OR q.shared=1) ORDER BY q.updated_at DESC,q.id DESC LIMIT 6", ws, c.UID())
	if err != nil {
		return "", nil, err
	}
	open, err := db.All("SELECT q.id,q.title,u.name AS who FROM desk_asks q LEFT JOIN users u ON u.id=q.user_id WHERE q.workspace_id=? AND q.shared=1 AND q.blind=1 AND q.user_id<>? AND q.erased=0 AND NOT EXISTS(SELECT 1 FROM desk_votes v WHERE v.ask_id=q.id AND v.user_id=?) ORDER BY q.id DESC LIMIT 4", ws, c.UID(), c.UID())
	if err != nil {
		return "", nil, err
	}
	vs, err := d.votes(ws, "", false, 0)
	if err != nil {
		return "", nil, err
	}
	board := scoreboard(vs)
	if len(board) > 5 {
		board = board[:5]
	}
	return "dashboard", Row{"Title": "Overview", "Beams": d.mine(c, set), "Today": spent(day), "Month": spent(day[:7]), "Whose": who, "Steps": steps, "Left": left, "Recent": recent, "Waiting": open, "Board": board, "Me": c.UID(), "Models": models,
		"Samples": db.Int("SELECT COUNT(*) FROM desk_asks WHERE workspace_id=? AND sample=1", ws) > 0}, nil
}
