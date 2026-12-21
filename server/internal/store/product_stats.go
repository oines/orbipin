package store

import (
	"context"
	_ "embed"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed product.sql
var productSQL string

const dayMS = int64(86400000)

type counts map[string]int64

type deviceSample struct {
	Platform, OS, Family string
	Recent               bool
}

type accountUsage struct {
	Login        int64
	First, Stock counts
	Days         map[int64]counts
	Devices      []deviceSample
}

type productRollup struct {
	counts
	day, start, now int64
	durations       map[string][]int64
	load            []int64
}

func newRollup(ctx context.Context, tx pgx.Tx, now int64) (*productRollup, error) {
	p := &productRollup{counts: counts{}, day: now/dayMS - 1, now: now, durations: map[string][]int64{}}
	var deleted int64
	if err := tx.QueryRow(ctx, `SELECT started_ms,coalesce((SELECT deleted FROM product_totals WHERE day_no=$1),0) FROM product_epoch`, p.day).Scan(&p.start, &deleted); err != nil {
		return nil, err
	}
	p.counts["deleted_accounts"] = deleted
	p.counts["observed_days"] = max(0, p.day+1-(p.start+dayMS-1)/dayMS)
	return p, nil
}

func (p *productRollup) read(ctx context.Context, tx pgx.Tx, id string) error {
	var u accountUsage
	if err := tx.QueryRow(ctx, productSQL, id, p.now, p.day).Scan(&u.Login, &u.First, &u.Days, &u.Stock, &u.Devices); err != nil {
		return err
	}
	if u.Login > 0 {
		p.include(u)
	}
	return nil
}

func (c counts) mark(key string, yes bool) {
	if yes {
		c[key]++
	}
}

func (c counts) bucket(key string, n int64) {
	suffix := "11_plus"
	switch {
	case n <= 3:
		suffix = strconv.FormatInt(n, 10)
	case n <= 5:
		suffix = "4_5"
	case n <= 10:
		suffix = "6_10"
	}
	c[key+"_"+suffix]++
}

func (d counts) active() bool {
	return d["action"]+d["agent_issued"]+d["agent_revoked"]+d["create_example"]+d["create_manual"]+d["manual_run"]+d["edit"] > 0
}

func (p *productRollup) include(u accountUsage) {
	c := p.counts
	for k, n := range u.Stock {
		c[k] += n
	}
	for _, name := range []string{"programs", "active_cards", "widget_cards"} {
		c.bucket(name, u.Stock[name])
	}
	c.mark("has_program", u.Stock["programs"] > 0)
	c.mark("has_widgets", u.Stock["widget_cards"] > 0)
	c.mark("has_agent", u.Stock["agents"] > 0)
	if ms := u.Stock["script_ms"]; u.Stock["attempts"] > 0 {
		c["resource_accounts"]++
		p.load = append(p.load, ms)
	}
	p.devices(u.Devices)
	p.funnel(u)
	today := u.Days[p.day]
	for _, key := range strings.Fields("agent_issued agent_used agent_revoked action manual_run edit agent_create_failed example_failed create_manual create_agent create_example program_deleted program_life_ms disabled enabled card_deleted output automated job_action job_timer job_webhook job_manual job_failed action_failed notification_sent live_start live_end live_duration delivery_failed limit_hit") {
		n := today[key]
		c[key] += n
		c.mark(key+"_accounts", n > 0)
	}
	c.mark("affected", today["job_failed"]+today["delivery_failed"] > 0)
	c.mark("new_day", u.Login/dayMS == p.day)
	c.mark("new_previous", u.Login/dayMS == p.day-1)
	c.mark("new_week", u.Login/dayMS <= p.day && u.Login/dayMS > p.day-7)
	c.mark("new_prev_week", u.Login/dayMS <= p.day-7 && u.Login/dayMS > p.day-14)
	var active, auto, prior, older, priorAuto bool
	for day, v := range u.Days {
		age := p.day - day
		if age < 0 || age >= 30 {
			continue
		}
		if v.active() {
			switch {
			case age < 7:
				active = true
			case age < 14:
				prior = true
			default:
				older = true
			}
		}
		if v["automated"] > 0 {
			if age < 7 {
				auto = true
			} else if age < 14 {
				priorAuto = true
			}
		}
	}
	c.mark("dau", today.active())
	c.mark("wau", active)
	c.mark("mau", active || prior || older)
	c.mark("prev_wau", prior)
	c.mark("lost", prior && !active)
	c.mark("returning", active && !prior && older)
	c.mark("auto_week", auto)
	c.mark("auto_prev", priorAuto)
	c.mark("auto_both", auto && priorAuto)
	c.mark("active_and_auto", active && auto)
	// Each mature cohort appears on the day it is evaluated. A second
	// window pools the 30 most recent mature cohorts, weighting by accounts.
	age := p.day - u.Login/dayMS
	if u.Login < p.start {
		return
	}
	for _, n := range []int64{1, 7, 14, 30} {
		if age < n || age >= n+30 {
			continue
		}
		follow := u.Days[u.Login/dayMS+n]
		k := fmt.Sprintf("d%d", n)
		if age == n {
			c[k+"_base"]++
			c.mark(k+"_active", follow.active())
			c.mark(k+"_auto", follow["automated"] > 0)
		}
		c[k+"_eligible"]++
		c.mark(k+"_retained", follow.active())
		c.mark(k+"_served", follow["automated"] > 0)
	}
}

func (p *productRollup) devices(samples []deviceSample) {
	c := p.counts
	var recent int
	for _, d := range samples {
		c["devices"]++
		c["platform_"+d.Platform]++
		c["family_"+d.Family]++
		if d.OS != "" {
			c["os_"+d.Platform+"_"+d.OS]++
		}
		if d.Recent {
			recent++
		}
	}
	c.mark("multi_device", len(samples) > 1)
	c.mark("multi_recent", recent > 1)
}

func (p *productRollup) funnel(u accountUsage) {
	c, f := p.counts, u.First
	if u.Login < p.start {
		return
	}
	c["tracked"]++
	for _, key := range []string{"agent_issued", "agent_used", "create_agent", "create_manual", "create_example", "first_run", "output", "agent_run", "agent_output", "example_output"} {
		if ms := f[key]; ms >= u.Login {
			c["first_"+key]++
			p.durations[key] = append(p.durations[key], (ms-u.Login)/1000)
		}
	}
	// Agent authentication timestamps may be written asynchronously.
	// Starting from a confirmed agent creation is stronger than a link read.
	if u.Login+dayMS <= p.now {
		c["mature"]++
		for _, key := range []string{"create_example", "create_agent", "agent_output", "output"} {
			c.mark("day1_"+key, f[key] >= u.Login && f[key] < u.Login+dayMS)
		}
	}
	if created := f["create_agent"]; created >= u.Login && created+dayMS <= p.now {
		c["agent_ready"]++
		c.mark("agent_ready_output", f["agent_output"] >= created && f["agent_output"] < created+dayMS)
	}
}

func (p *productRollup) finish() counts {
	for key, s := range p.durations {
		sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
		p.counts["p50_"+key] = s[(len(s)-1)/2]
	}
	sort.Slice(p.load, func(i, j int) bool { return p.load[i] > p.load[j] })
	for _, ms := range p.load[:(len(p.load)+9)/10] {
		p.counts["top_script_ms"] += ms
	}
	return p.counts
}
