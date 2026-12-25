package app

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/imranbru99/maxai-alternative-source-code/internal/platform"
)

// kinds are the things the simple check looks for.
var kinds = []struct{ Key, One, Many string }{{"email", "e-mail address", "e-mail addresses"}, {"phone", "phone number", "phone numbers"}, {"card", "card number", "card numbers"}, {"words", "own word", "own words"}}

var (
	mailRe  = regexp.MustCompile(`[\p{L}\p{N}._%+\-]+@[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)+`)
	digitRe = regexp.MustCompile(`[+(]?[0-9](?:[ ().\-/]{0,2}[0-9]){6,24}`)
	dateRe  = regexp.MustCompile(`^(?:\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}[-./]\d{1,2}[-./]\d{2,4})`)
	usRe    = regexp.MustCompile(`^\(?[2-9]\d\d\)?[ .\-]?[2-9]\d\d[ .\-]\d{4}$`)
	zeros   = []rune{'０', '٠', '۰', '০', '०'}
)

// plain writes digits of other scripts as 0 to 9 and drops invisible characters.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x80 {
			return r
		}
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		if unicode.IsSpace(r) {
			return ' '
		}
		if r == '‐' || r == '‑' || r == '‒' || r == '–' {
			return '-'
		}
		for _, z := range zeros {
			if r >= z && r <= z+9 {
				return '0' + r - z
			}
		}
		return r
	}, s)
}

func luhn(d string) bool {
	sum, twice := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if twice {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum, twice = sum+n, !twice
	}
	return sum%10 == 0 && strings.Trim(d, "0") != ""
}

// find counts what the simple check sees in a text. It works with patterns and misses things.
func find(text, words string) map[string]int {
	out, s := map[string]int{}, plain(text)
	out["email"] = len(mailRe.FindAllString(s, -1))
	for _, m := range digitRe.FindAllString(mailRe.ReplaceAllString(s, " "), -1) {
		d := strings.Map(func(r rune) rune {
			if r < '0' || r > '9' {
				return -1
			}
			return r
		}, m)
		switch {
		case len(d) >= 13 && len(d) <= 19 && m[0] != '+' && luhn(d):
			out["card"]++
		case dateRe.MatchString(m):
		case m[0] == '+' && len(d) >= 8 && len(d) <= 15, (d[0] == '0') && len(d) >= 9 && len(d) <= 15, usRe.MatchString(m):
			out["phone"]++
		}
	}
	low := []rune(strings.ToLower(s))
	for _, w := range strings.Split(words, "\n") {
		w := []rune(strings.ToLower(strings.TrimSpace(plain(w))))
		if len(w) == 0 {
			continue
		}
		for i := 0; i+len(w) <= len(low); i++ {
			if slices.Equal(low[i:i+len(w)], w) && (i == 0 || !letter(low[i-1])) && (i+len(w) == len(low) || !letter(low[i+len(w)])) {
				out["words"]++
				break
			}
		}
	}
	return out
}

func letter(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// verdict says which models may receive a text.
type verdict struct {
	found []string           // rules that apply, with the reason
	stop  map[int64][]string // model id -> rules that forbid it
	warn  map[int64][]string
}

func ids(csv string) []int64 {
	out := []int64{}
	for _, p := range strings.Split(csv, ",") {
		if n, err := strconv.ParseInt(p, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// judge checks a text and its labels against the rules of the workspace.
func (d *desk) judge(ws int64, labels, text string, models []int64) (verdict, error) {
	v := verdict{stop: map[int64][]string{}, warn: map[int64][]string{}}
	rules, err := d.a.DB.All("SELECT * FROM desk_rules WHERE workspace_id=? AND active=1 ORDER BY id", ws)
	if err != nil {
		return v, err
	}
	for _, r := range rules {
		why := []string{}
		if slices.Contains(ids(labels), r.I("id")) {
			why = append(why, "marked by hand")
		}
		seen := find(text, r.S("words"))
		for _, k := range kinds {
			if n := seen[k.Key]; n > 0 && slices.Contains(strings.Split(r.S("finds"), ","), k.Key) {
				word := k.Many
				if n == 1 {
					word = k.One
				}
				why = append(why, fmt.Sprintf("%d %s", n, word))
			}
		}
		if len(why) == 0 {
			continue
		}
		v.found = append(v.found, r.S("name")+" ("+strings.Join(why, ", ")+")")
		ok, err := d.a.DB.All("SELECT model_id FROM desk_rule_models WHERE rule_id=?", r.I("id"))
		if err != nil {
			return v, err
		}
		for _, m := range models {
			if slices.ContainsFunc(ok, func(x Row) bool { return x.I("model_id") == m }) {
				continue
			}
			if r.S("act") == "stop" {
				v.stop[m] = append(v.stop[m], r.S("name"))
			} else {
				v.warn[m] = append(v.warn[m], r.S("name"))
			}
		}
	}
	return v, nil
}

func (d *desk) ruleRoutes() {
	a := d.a
	page := func(c *platform.Ctx, edit Row) error {
		rs, err := a.DB.All("SELECT * FROM desk_rules WHERE workspace_id=? ORDER BY id", c.WSID())
		if err != nil {
			return err
		}
		ms, err := a.DB.All("SELECT id,name,active FROM desk_models WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		for _, r := range append(rs, edit) {
			if r == nil {
				continue
			}
			names, on := []string{}, map[string]bool{}
			rows, _ := a.DB.All("SELECT m.id,m.name FROM desk_rule_models x JOIN desk_models m ON m.id=x.model_id WHERE x.rule_id=? ORDER BY m.name", r.I("id"))
			for _, m := range rows {
				names, on[m.S("id")] = append(names, m.S("name")), true
			}
			looks := []string{}
			for _, k := range kinds {
				if slices.Contains(strings.Split(r.S("finds"), ","), k.Key) {
					looks, on[k.Key] = append(looks, k.Many), true
				}
			}
			r["models"], r["looks"], r["on"] = strings.Join(names, ", "), strings.Join(looks, ", "), on
		}
		if edit == nil {
			edit = Row{"act": "stop", "active": int64(1), "on": map[string]bool{}}
		}
		out := Row{"Title": "Data rules", "Rows": rs, "Models": ms, "Kinds": kinds, "Edit": edit, "Write": c.Can("manager")}
		if t := c.R.PostFormValue("try"); t != "" {
			all := []int64{}
			for _, m := range ms {
				all = append(all, m.I("id"))
			}
			v, err := d.judge(c.WSID(), "", t, all)
			if err != nil {
				return err
			}
			res := []Row{}
			for _, m := range ms {
				state, by := "allowed", []string{}
				if x := v.warn[m.I("id")]; len(x) > 0 {
					state, by = "warning", x
				}
				if x := v.stop[m.I("id")]; len(x) > 0 {
					state, by = "stopped", x
				}
				res = append(res, Row{"name": m.S("name"), "state": state, "by": strings.Join(by, ", ")})
			}
			out["Try"], out["Tried"], out["Found"] = t, res, strings.Join(v.found, "; ")
		}
		return c.Render("rules", out)
	}
	a.Member("GET /app/rules", "viewer", func(c *platform.Ctx) error { return page(c, nil) })
	a.Member("POST /app/rules/try", "viewer", func(c *platform.Ctx) error {
		if len(c.F("try")) > 20000 {
			return platform.UserError("Use a shorter text to try the rules.")
		}
		return page(c, nil)
	})
	a.Member("GET /app/rules/{id}", "manager", func(c *platform.Ctx) error {
		r, err := a.Record("desk_rules", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return page(c, r)
	})
	save := func(c *platform.Ctx, id int64) error {
		name, words := c.F("name"), strings.ReplaceAll(c.F("words"), "\r", "")
		if name == "" || len(name) > 80 {
			return platform.UserError("Name the rule, for example “Customer data”. Use at most 80 characters.")
		}
		if len(words) > 10000 || strings.Count(words, "\n") > 300 {
			return platform.UserError("Use at most 300 own words.")
		}
		act := c.F("act")
		if act != "stop" && act != "warn" {
			return platform.UserError("Choose what happens: warn or stop.")
		}
		finds := []string{}
		for _, k := range kinds {
			if slices.Contains(c.R.Form["finds"], k.Key) || k.Key == "words" && words != "" {
				finds = append(finds, k.Key)
			}
		}
		rec := []any{name, strings.Join(finds, ","), words, act, c.F("active") == "1"}
		tx, err := a.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if id > 0 {
			res, err := tx.Exec("UPDATE desk_rules SET name=?,finds=?,words=?,act=?,active=? WHERE id=? AND workspace_id=?", append(rec, id, c.WSID())...)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return platform.ErrNotFound
			}
		} else {
			res, err := tx.Exec("INSERT INTO desk_rules(name,finds,words,act,active,workspace_id,created_at) VALUES(?,?,?,?,?,?,?)", append(rec, c.WSID(), platform.Now())...)
			if err != nil {
				return err
			}
			id, _ = res.LastInsertId()
		}
		if _, err := tx.Exec("DELETE FROM desk_rule_models WHERE rule_id=?", id); err != nil {
			return err
		}
		for _, m := range c.R.Form["models"] {
			if _, err := tx.Exec("INSERT OR IGNORE INTO desk_rule_models(rule_id,model_id,workspace_id) SELECT ?,id,workspace_id FROM desk_models WHERE id=? AND workspace_id=?", id, m, c.WSID()); err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		c.Audit("rule.save", name)
		return c.Go("/app/rules", "Rule saved.")
	}
	a.Member("POST /app/rules", "manager", func(c *platform.Ctx) error { return save(c, 0) })
	a.Member("POST /app/rules/{id}", "manager", func(c *platform.Ctx) error { return save(c, c.ID("id")) })
	a.Member("POST /app/rules/{id}/delete", "manager", func(c *platform.Ctx) error {
		n, err := a.DB.Changed("DELETE FROM desk_rules WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID())
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		_, _ = a.DB.Run("DELETE FROM desk_rule_models WHERE rule_id=?", c.ID("id"))
		c.Audit("rule.delete", itoa(c.ID("id")))
		return c.Go("/app/rules", "Rule deleted.")
	})
}
