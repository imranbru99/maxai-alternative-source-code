package app

import (
	"slices"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// beam describes how full a budget is.
func (d *desk) beam(b Row, ref int64, name, day, cur string) Row {
	t, _ := d.a.DB.One("SELECT spent,held FROM desk_tally WHERE workspace_id=? AND scope=? AND ref=? AND period=?", b.I("workspace_id"), b.S("scope"), ref, periodOf(b, day))
	spent, held, total := t.I("spent"), t.I("held"), b.I("amount")
	pct := int64(100)
	if total > 0 {
		pct = min(100, (spent+held)/max(1, total/1000)/10)
	} else if spent+held == 0 {
		pct = 0
	}
	state := "ok"
	if pct >= b.I("warn") {
		state = "warn"
	}
	if spent+held >= total && total > 0 {
		state = "full"
	}
	when := "today"
	if b.S("period") == "month" {
		when = "this month"
	}
	return Row{"id": b.I("id"), "name": name, "when": when, "spent": amount(spent, cur), "held": held, "held_x": amount(held, cur), "total": amount(total, cur), "left": amount(max(0, total-spent-held), cur), "pct": pct, "warn": b.I("warn"), "hard": b.B("hard"), "state": state}
}

// mine returns the budgets that a person should see on the first page.
func (d *desk) mine(c *platform.Ctx, set Row) []Row {
	out, day := []Row{}, dayOf(platform.Now(), zone(set))
	bs, _ := applying(d.a.DB, spender{ws: c.WSID(), user: c.UID()})
	for _, b := range bs {
		if b.S("scope") == "person" {
			out = append(out, d.beam(b, c.UID(), "You", day, set.S("currency")))
		} else if c.Can("manager") {
			out = append(out, d.beam(b, 0, "Workspace", day, set.S("currency")))
		}
	}
	return out
}

func (d *desk) budgetRoutes() {
	a := d.a
	a.Member("GET /app/budgets", "manager", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		day, cur := dayOf(platform.Now(), zone(set)), set.S("currency")
		bs, err := a.DB.All("SELECT * FROM desk_budgets WHERE workspace_id=? ORDER BY CASE scope WHEN 'workspace' THEN 0 WHEN 'person' THEN 1 ELSE 2 END,period,ref", c.WSID())
		if err != nil {
			return err
		}
		people, err := a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? ORDER BY u.name", c.WSID())
		if err != nil {
			return err
		}
		progs, err := a.DB.All("SELECT id,name FROM desk_progs WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		rows := []Row{}
		for _, b := range bs {
			r := Row{"rec": b, "warn": b.I("warn"), "hard": b.B("hard"), "amount": dec(b.I("amount"), costPlaces, 2)}
			beams, who, each := []Row{}, people, "Each person"
			if b.S("scope") == "program" {
				who, each = progs, "Each program"
			}
			switch {
			case b.S("scope") == "workspace":
				r["title"] = "Whole workspace"
				beams = append(beams, d.beam(b, 0, "Used so far", day, cur))
			case b.I("ref") == 0:
				r["title"] = each
				for _, p := range who {
					beams = append(beams, d.beam(b, p.I("id"), p.S("name"), day, cur))
				}
				slices.SortStableFunc(beams, func(x, y Row) int { return int(y.I("pct") - x.I("pct")) })
				if len(beams) > 12 {
					r["more"] = len(beams) - 12
					beams = beams[:12]
				}
			default:
				name := "Someone who left"
				if b.S("scope") == "program" {
					name = "A deleted program"
				}
				for _, p := range who {
					if p.I("id") == b.I("ref") {
						name = p.S("name")
					}
				}
				r["title"] = name
				beams = append(beams, d.beam(b, b.I("ref"), "Used so far", day, cur))
			}
			r["beams"] = beams
			rows = append(rows, r)
		}
		unpriced := []string{}
		ms, _ := a.DB.All("SELECT id,name FROM desk_models WHERE workspace_id=? AND active=1 ORDER BY name", c.WSID())
		for _, m := range ms {
			if p, _ := priceAt(a.DB, m.I("id"), platform.Now()); p == nil {
				unpriced = append(unpriced, m.S("name"))
			}
		}
		return c.Render("budgets", Row{"Title": "Budgets", "Rows": rows, "People": people, "Progs": progs, "Set": set, "Now": time.Now().In(zone(set)).Format("2 January 2006, 15:04"), "Unpriced": unpriced})
	})
	read := func(c *platform.Ctx) (Row, error) {
		n, err := parseDec(c.F("amount"), 6)
		if err != nil {
			return nil, platform.UserError("The amount: " + err.Error() + ".")
		}
		if n > 1_000_000_000_000 {
			return nil, platform.UserError("A budget can be at most 1000000.")
		}
		warn, err := whole(c.F("warn"), "The warning", 80, 1, 100)
		if err != nil {
			return nil, err
		}
		return Row{"amount": n * 1000, "warn": warn, "hard": c.F("hard") == "1"}, nil
	}
	a.Member("POST /app/budgets", "manager", func(c *platform.Ctx) error {
		b, err := read(c)
		if err != nil {
			return err
		}
		scope, ref, period := c.F("scope"), int64(0), c.F("period")
		if period != "day" && period != "month" {
			return platform.UserError("Choose a day or a month.")
		}
		switch scope {
		case "workspace":
		case "person":
			if ref = (Row{"n": c.F("person")}).I("n"); ref > 0 && a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=?", c.WSID(), ref) == 0 {
				return platform.UserError("Choose a person of this workspace.")
			}
		case "program":
			if ref = (Row{"n": c.F("program")}).I("n"); ref > 0 {
				if _, err := a.Record("desk_progs", c.WSID(), ref); err != nil {
					return platform.UserError("Choose a program of this workspace.")
				}
			}
		default:
			return platform.UserError("Choose what the budget is for.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM desk_budgets WHERE workspace_id=? AND scope=? AND ref=? AND period=?", c.WSID(), scope, ref, period) > 0 {
			return platform.UserError("There is a budget for this already. Change that one.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM desk_budgets WHERE workspace_id=?", c.WSID()) >= 200 {
			return platform.UserError("A workspace can have 200 budgets.")
		}
		b["workspace_id"], b["scope"], b["ref"], b["period"], b["created_at"] = c.WSID(), scope, max(0, ref), period, platform.Now()
		if _, err := a.DB.Insert("desk_budgets", b); err != nil {
			return err
		}
		c.Audit("budget.add", scope+" "+period+" "+c.F("amount"))
		return c.Go("/app/budgets", "Budget added. What was spent in this period already counts.")
	})
	a.Member("POST /app/budgets/{id}", "manager", func(c *platform.Ctx) error {
		if _, err := a.Record("desk_budgets", c.WSID(), c.ID("id")); err != nil {
			return err
		}
		b, err := read(c)
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("UPDATE desk_budgets SET amount=?,warn=?,hard=? WHERE id=? AND workspace_id=?", b["amount"], b["warn"], b["hard"], c.ID("id"), c.WSID()); err != nil {
			return err
		}
		_, _ = a.DB.Run("DELETE FROM desk_told WHERE budget_id=?", c.ID("id"))
		c.Audit("budget.change", itoa(c.ID("id"))+" to "+c.F("amount"))
		return c.Go("/app/budgets", "Budget changed.")
	})
	a.Member("POST /app/budgets/{id}/delete", "manager", func(c *platform.Ctx) error {
		if _, err := a.Record("desk_budgets", c.WSID(), c.ID("id")); err != nil {
			return err
		}
		_, _ = a.DB.Run("DELETE FROM desk_told WHERE budget_id=?", c.ID("id"))
		if _, err := a.DB.Run("DELETE FROM desk_budgets WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID()); err != nil {
			return err
		}
		c.Audit("budget.delete", itoa(c.ID("id")))
		return c.Go("/app/budgets", "Budget deleted.")
	})
}

func (d *desk) settingRoutes() {
	a := d.a
	locked := func(ws int64) bool {
		return a.DB.Int("SELECT COUNT(*) FROM desk_prices WHERE workspace_id=?", ws) > 0 || a.DB.Int("SELECT COUNT(*) FROM desk_budgets WHERE workspace_id=?", ws) > 0
	}
	a.Member("GET /app/desk", "manager", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		return c.Render("desk", Row{"Title": "Money, time and texts", "Set": set, "Locked": locked(c.WSID()), "Now": time.Now().In(zone(set)).Format("2 January 2006, 15:04"), "Days": []int64{7, 30, 90, 365, 0},
			"Texts": a.DB.Int("SELECT COUNT(*) FROM desk_asks WHERE workspace_id=? AND erased=0", c.WSID()), "Logged": a.DB.Int("SELECT COUNT(*) FROM desk_texts WHERE workspace_id=?", c.WSID())})
	})
	a.Member("POST /app/desk", "manager", func(c *platform.Ctx) error {
		set := d.settings(c.WSID())
		cur, tz := c.F("currency"), c.F("tz")
		if cur == "" || locked(c.WSID()) {
			cur = set.S("currency")
		}
		if !currencyRe.MatchString(cur) {
			return platform.UserError("Write the currency with three capital letters, such as USD or BDT.")
		}
		l, err := time.LoadLocation(tz)
		if err != nil || tz == "" || tz == "Local" {
			return platform.UserError("Enter a time zone such as Asia/Dhaka.")
		}
		days, err := whole(c.F("keep_days"), "The time to keep texts", 90, 0, 3650)
		if err != nil {
			return err
		}
		if _, err := a.DB.Run("UPDATE desk_settings SET currency=?,tz=?,keep_days=?,texts=? WHERE workspace_id=?", cur, tz, days, c.F("texts") == "1", c.WSID()); err != nil {
			return err
		}
		if tz != set.S("tz") {
			if err := d.rebuild(c.WSID(), l); err != nil {
				return err
			}
		}
		c.Audit("desk.settings", tz+", texts "+c.F("texts")+", days "+itoa(days))
		return c.Go("/app/desk", "Saved.")
	})
	a.Member("POST /app/desk/erase", "manager", func(c *platform.Ctx) error {
		d.eraseTexts(c.WSID(), platform.Now()+1)
		d.flush()
		c.Audit("desk.erase", "all question and answer texts")
		return c.Go("/app/desk", "All texts of questions, answers and programs were deleted. Numbers, judgements and the library stay.")
	})
}
