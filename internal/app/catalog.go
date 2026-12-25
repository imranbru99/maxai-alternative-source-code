package app

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/maxai-alternative-source-code/internal/agent"
	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

var (
	aliasRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,59}$`)
	slugRe  = regexp.MustCompile(`[^a-z0-9]+`)
)

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

// room fails when the plan has no place for one more record.
func (d *desk) room(c *platform.Ctx, limit, table, what string) error {
	if n, ok := d.a.PlanOf(c.WS).Limits[limit]; ok && n >= 0 && d.a.DB.Int("SELECT COUNT(*) FROM "+table+" WHERE workspace_id=?", c.WSID()) >= n {
		return platform.UserError(fmt.Sprintf("Your plan includes %d %s. Upgrade to add more.", n, what))
	}
	return nil
}

func (d *desk) connection(r Row) agent.Model {
	return agent.Model{Base: r.S("base"), Key: d.a.Open(r.S("secret")), AllowPrivate: d.a.Cfg.AllowPrivateNet}
}

func priceText(p Row) string {
	return fmt.Sprintf("%s in, %s out", dec(p.I("in_price"), pricePlaces, 2), dec(p.I("out_price"), pricePlaces, 2)+" "+p.S("currency"))
}

func whole(s, what string, def, lo, hi int64) (int64, error) {
	if s == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < lo || n > hi {
		return 0, platform.UserError(fmt.Sprintf("%s must be a whole number from %d to %d.", what, lo, hi))
	}
	return n, nil
}

func (d *desk) catalogRoutes() {
	a := d.a
	a.Member("GET /app/models", "viewer", func(c *platform.Ctx) error {
		cs, err := a.DB.All("SELECT id,name,base,active,secret<>'' AS keyed,secret_at FROM desk_conns WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		ms, err := a.DB.All("SELECT * FROM desk_models WHERE workspace_id=? ORDER BY active DESC,name", c.WSID())
		if err != nil {
			return err
		}
		for _, m := range ms {
			if p, _ := priceAt(a.DB, m.I("id"), platform.Now()); p != nil {
				m["price"] = priceText(p)
			}
		}
		for _, x := range cs {
			mine := []Row{}
			for _, m := range ms {
				if m.I("conn_id") == x.I("id") {
					mine = append(mine, m)
				}
			}
			x["models"] = mine
			if !c.Can("manager") {
				x["base"] = ""
			}
		}
		return c.Render("models", Row{"Title": "Models and prices", "Conns": cs, "Write": c.Can("manager"), "Private": a.Cfg.AllowPrivateNet})
	})
	form := func(c *platform.Ctx, r Row, names []string, listed bool) error {
		n := int64(0)
		if r.I("id") > 0 {
			n = a.DB.Int("SELECT COUNT(*) FROM desk_models WHERE conn_id=?", r.I("id"))
		}
		keyed := r.S("secret") != ""
		delete(r, "secret")
		title := "New connection"
		if r.I("id") > 0 {
			title = r.S("name")
		}
		return c.Render("connect", Row{"Title": title, "Rec": r, "Keyed": keyed, "Names": names, "Listed": listed, "Used": n, "Private": a.Cfg.AllowPrivateNet})
	}
	a.Member("GET /app/connect", "manager", func(c *platform.Ctx) error { return form(c, Row{"active": int64(1)}, nil, false) })
	a.Member("GET /app/connect/{id}", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_conns", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return form(c, r, nil, false)
	})
	a.Member("POST /app/connect/{id}/names", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_conns", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if !a.Allow("names:"+itoa(c.WSID()), 20, time.Minute) {
			return platform.UserError("Too many requests. Wait a minute.")
		}
		names, err := d.connection(r).Names(c.R.Context())
		if err != nil {
			return platform.UserError("The list could not be read: " + err.Error() + ". You can still type the name of a model.")
		}
		return form(c, r, names, true)
	})
	save := func(c *platform.Ctx, old Row) error {
		name, base := c.F("name"), strings.TrimRight(c.F("base"), "/")
		if name == "" || len(name) > 80 {
			return platform.UserError("Name the connection. Use at most 80 characters.")
		}
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(base) > 300 {
			return platform.UserError("The address must start with https:// or http://, for example https://models.example.com/v1.")
		}
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return platform.UserError("Write the address without a name, a password or a question mark. The key has its own field.")
		}
		secret, at, msg := old.S("secret"), old.I("secret_at"), "Connection saved."
		if secret != "" && base != old.S("base") {
			secret, at, msg = "", 0, "Connection saved. The address is new, so the old key was removed. Enter the key for the new address."
		}
		if k := c.F("key"); k != "" {
			if len(k) > 4000 || strings.ContainsAny(k, "\r\n") {
				return platform.UserError("This does not look like a key.")
			}
			secret, at, msg = a.Seal(k), platform.Now(), "Connection saved."
		} else if c.F("clear") == "1" {
			secret, at = "", 0
		}
		id := old.I("id")
		if id > 0 {
			_, err = a.DB.Run("UPDATE desk_conns SET name=?,base=?,secret=?,secret_at=?,active=? WHERE id=? AND workspace_id=?", name, base, secret, at, c.F("active") == "1", id, c.WSID())
		} else {
			if a.DB.Int("SELECT COUNT(*) FROM desk_conns WHERE workspace_id=?", c.WSID()) >= 50 {
				return platform.UserError("A workspace can have 50 connections.")
			}
			id, err = a.DB.Insert("desk_conns", Row{"workspace_id": c.WSID(), "name": name, "base": base, "secret": secret, "secret_at": at, "active": c.F("active") == "1", "created_at": platform.Now()})
		}
		if err != nil {
			return err
		}
		c.Audit("connection.save", name)
		return c.Go("/app/connect/"+itoa(id), msg)
	}
	a.Member("POST /app/connect", "manager", func(c *platform.Ctx) error { return save(c, nil) })
	a.Member("POST /app/connect/{id}", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_conns", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return save(c, r)
	})
	a.Member("POST /app/connect/{id}/delete", "manager", func(c *platform.Ctx) error {
		n, err := a.DB.Changed("DELETE FROM desk_conns WHERE id=? AND workspace_id=? AND NOT EXISTS(SELECT 1 FROM desk_models WHERE conn_id=desk_conns.id)", c.ID("id"), c.WSID())
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := a.Record("desk_conns", c.WSID(), c.ID("id")); err != nil {
				return err
			}
			return platform.UserError("This connection still has models. Delete them first, or switch the connection off.")
		}
		d.flush()
		c.Audit("connection.delete", itoa(c.ID("id")))
		return c.Go("/app/models", "Connection and key deleted.")
	})

	a.Member("GET /app/models/add", "manager", func(c *platform.Ctx) error {
		cs, err := a.DB.All("SELECT id,name FROM desk_conns WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		if len(cs) == 0 {
			return c.Go("/app/connect", "Add a connection first. A model belongs to one.")
		}
		remote := platform.Trunc(200, c.F("remote"))
		return c.Render("model_form", Row{"Title": "New model", "Conns": cs, "Rec": Row{"conn_id": c.F("conn"), "remote": remote, "name": remote, "max_out": int64(1024), "ask_usage": int64(1), "active": int64(1), "cap_field": "max_tokens"}})
	})
	model := func(c *platform.Ctx, old Row) error {
		conn, err := a.Record("desk_conns", c.WSID(), Row{"n": c.F("conn_id")}.I("n"))
		if err != nil {
			return platform.UserError("Choose a connection.")
		}
		name, remote, alias := c.F("name"), c.F("remote"), strings.ToLower(c.F("alias"))
		if name == "" || len(name) > 80 || remote == "" || len(remote) > 200 {
			return platform.UserError("Enter a name for your team and the name that the service uses.")
		}
		if alias == "" {
			alias = strings.Trim(platform.Trunc(50, slug(name)), "-…")
		}
		if !aliasRe.MatchString(alias) {
			return platform.UserError("The short name for programs can have small letters, digits, points and dashes.")
		}
		ctx, err := whole(c.F("context"), "The context size", 0, 0, 100_000_000)
		if err != nil {
			return err
		}
		out, err := whole(c.F("max_out"), "The longest answer", 1024, 1, 1_000_000)
		if err != nil {
			return err
		}
		capField := "max_tokens"
		if c.F("cap_field") == "max_completion_tokens" {
			capField = "max_completion_tokens"
		}
		rec := []any{conn.I("id"), name, alias, remote, ctx, out, capField, c.F("ask_usage") == "1", platform.Trunc(500, c.F("note")), c.F("active") == "1"}
		id := old.I("id")
		if id > 0 {
			_, err = a.DB.Run("UPDATE desk_models SET conn_id=?,name=?,alias=?,remote=?,context=?,max_out=?,cap_field=?,ask_usage=?,note=?,active=? WHERE id=? AND workspace_id=?", append(rec, id, c.WSID())...)
		} else {
			if err := d.room(c, "models", "desk_models", "models"); err != nil {
				return err
			}
			id, err = a.DB.Run("INSERT INTO desk_models(conn_id,name,alias,remote,context,max_out,cap_field,ask_usage,note,active,workspace_id,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", append(rec, c.WSID(), platform.Now())...)
		}
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return platform.UserError("Another model has the short name “" + alias + "”. Choose a different one.")
			}
			return err
		}
		c.Audit("model.save", name)
		if old == nil {
			return c.Go("/app/models/"+itoa(id), "Model added. Enter its price next.")
		}
		return c.Go("/app/models/"+itoa(id), "Model saved.")
	}
	a.Member("POST /app/models", "manager", func(c *platform.Ctx) error { return model(c, nil) })
	a.Member("POST /app/models/{id}", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_models", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return model(c, r)
	})
	a.Member("GET /app/models/{id}", "viewer", func(c *platform.Ctx) error {
		r, err := a.Record("desk_models", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		set := d.settings(c.WSID())
		cur, _ := priceAt(a.DB, r.I("id"), platform.Now())
		ps, err := a.DB.All("SELECT p.*,u.name AS who,(SELECT COUNT(*) FROM desk_calls WHERE price_id=p.id) AS used FROM desk_prices p LEFT JOIN users u ON u.id=p.created_by WHERE p.model_id=? ORDER BY valid_from DESC,p.id DESC", r.I("id"))
		if err != nil {
			return err
		}
		for _, p := range ps {
			p["in"], p["out"] = dec(p.I("in_price"), pricePlaces, 2), dec(p.I("out_price"), pricePlaces, 2)
			p["rate_x"], p["from"] = dec(p.I("rate"), ratePlaces, 0), time.Unix(p.I("valid_from"), 0).In(zone(set)).Format("2 Jan 2006 15:04")
			switch {
			case p.I("valid_from") > platform.Now():
				p["state"] = "later"
			case p.I("id") == cur.I("id"):
				p["state"] = "now"
			}
		}
		cs, _ := a.DB.All("SELECT id,name FROM desk_conns WHERE workspace_id=? ORDER BY name", c.WSID())
		conn, _ := a.DB.One("SELECT name FROM desk_conns WHERE id=?", r.I("conn_id"))
		title := r.S("name")
		return c.Render("model_show", Row{"Title": title, "Rec": r, "Prices": ps, "Conns": cs, "Conn": conn.S("name"), "Set": set, "Today": time.Now().In(zone(set)).Format("2006-01-02"), "Write": c.Can("manager"), "Calls": a.DB.Int("SELECT COUNT(*) FROM desk_calls WHERE model_id=?", r.I("id"))})
	})
	a.Member("POST /app/models/{id}/delete", "manager", func(c *platform.Ctx) error {
		id := c.ID("id")
		if _, err := a.Record("desk_models", c.WSID(), id); err != nil {
			return err
		}
		d.ledger.Lock()
		defer d.ledger.Unlock()
		if a.DB.Int("SELECT COUNT(*) FROM desk_calls WHERE model_id=?", id) > 0 || a.DB.Int("SELECT COUNT(*) FROM desk_seats WHERE model_id=?", id) > 0 {
			return platform.UserError("This model has calls or answers in the records. Switch it off instead, so that old costs and judgements keep their model.")
		}
		for _, t := range []string{"desk_prices", "desk_rule_models", "desk_prog_models"} {
			if _, err := a.DB.Run("DELETE FROM "+t+" WHERE model_id=? AND workspace_id=?", id, c.WSID()); err != nil {
				return err
			}
		}
		if _, err := a.DB.Run("DELETE FROM desk_models WHERE id=? AND workspace_id=?", id, c.WSID()); err != nil {
			return err
		}
		c.Audit("model.delete", itoa(id))
		return c.Go("/app/models", "Model deleted.")
	})
	a.Member("POST /app/models/{id}/price", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_models", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		set := d.settings(c.WSID())
		p, err := readPrice(c.F, set)
		if err != nil {
			return platform.UserError(upper(err.Error()) + ".")
		}
		at := platform.Now()
		if s := c.F("valid_from"); s != "" {
			t, err := time.ParseInLocation("2006-01-02", s, zone(set))
			if err != nil || t.Year() < 2000 || t.Year() > 2100 {
				return platform.UserError("Enter the first day of the price as a date.")
			}
			if t.Format("2006-01-02") != time.Now().In(zone(set)).Format("2006-01-02") {
				at = t.Unix()
			}
		}
		p["workspace_id"], p["model_id"], p["valid_from"], p["created_by"], p["created_at"] = c.WSID(), r.I("id"), at, c.UID(), platform.Now()
		if _, err := a.DB.Insert("desk_prices", p); err != nil {
			return err
		}
		c.Audit("price.add", r.S("name")+" "+priceText(p))
		return c.Go("/app/models/"+itoa(r.I("id")), "Price added. Costs that are already recorded stay as they are.")
	})
	a.Member("POST /app/prices/{id}/delete", "manager", func(c *platform.Ctx) error {
		p, err := a.Record("desk_prices", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		d.ledger.Lock()
		n, err := a.DB.Changed("DELETE FROM desk_prices WHERE id=? AND NOT EXISTS(SELECT 1 FROM desk_calls WHERE price_id=desk_prices.id)", p.I("id"))
		d.ledger.Unlock()
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.UserError("Calls were counted with this price, so it stays in the list. Add a new price instead.")
		}
		c.Audit("price.delete", itoa(p.I("id")))
		return c.Go("/app/models/"+itoa(p.I("model_id")), "Price deleted.")
	})
}

// readPrice reads the amounts of a price form.
func readPrice(f func(string) string, set Row) (Row, error) {
	in, err := parseDec(f("in"), pricePlaces)
	if err != nil {
		return nil, fmt.Errorf("price for input: %w", err)
	}
	out, err := parseDec(f("out"), pricePlaces)
	if err != nil {
		return nil, fmt.Errorf("price for output: %w", err)
	}
	if in > 1_000_000_000_000 || out > 1_000_000_000_000 {
		return nil, errors.New("a price for one million tokens can be at most 1000000")
	}
	cur := strings.ToUpper(f("currency"))
	if cur == "" {
		cur = set.S("currency")
	}
	if !currencyRe.MatchString(cur) {
		return nil, errors.New("write the currency with three letters, such as USD or BDT")
	}
	rate := int64(1_000_000)
	if cur != set.S("currency") {
		if f("rate") == "" {
			return nil, fmt.Errorf("this workspace counts in %s, so enter how much one %s is worth in %s", set.S("currency"), cur, set.S("currency"))
		}
		if rate, err = parseDec(f("rate"), ratePlaces); err != nil || rate == 0 || rate > 1_000_000_000_000 {
			return nil, errors.New("the exchange rate must be a number above 0 with at most 6 places after the point")
		}
	}
	return Row{"in_price": in, "out_price": out, "currency": cur, "rate": rate}, nil
}

func upper(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}
