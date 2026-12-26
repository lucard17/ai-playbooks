package main

import (
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"
)

// The plugin's clocks (design.md, Decisions 22 to 25): a table of due rows, a tick that fires each row once on the server's time, and the
// rules of what each kind of row does. This file is the vocabulary: the rows, what a firing gives, the settings and the clock of the plugin;
// clockrules.go decides, clocktick.go runs the tick and says what a firing must say.

// The kinds of a clock row. A row is keyed by (run, kind, step, performer, n): the chains of a kind make the row n+1 when row n fires.
const (
	ClockGoCard      = "go-card"      // the go card of a request that came inside the quiet hours, ordered at their end
	ClockGoRemind    = "go-remind"    // a reminder to the approvers of a go card (performer: the card)
	ClockGoLapse     = "go-lapse"     // the run still `requested` after GoWithin is `lapsed`
	ClockWindow      = "window"       // a step's not-before has come: it is ready
	ClockWindowClose = "window-close" // a step's not-after has come with the step not started: the run stands
	ClockReadyWait   = "ready-wait"   // a ready step is not started: the actor is mentioned again, then the run stands
	ClockWithin      = "within"       // a started step is past its within: the curator is told (performer: the start time)
	ClockHolderWait  = "holder-wait"  // an overdue step has no mark: the holder is mentioned again, then the run stands
)

// Clock is one row of aipb_clock.
type Clock struct {
	ID        int64  `json:"id"`
	Run       string `json:"run"`
	Kind      string `json:"kind"`
	Step      string `json:"step,omitempty"`
	Performer string `json:"performer,omitempty"`
	DueAt     int64  `json:"due_at"`
	N         int    `json:"n"`
	// FiredAt is when the row fired (0: it has not). PostedAt is when what the firing had to say was delivered (0: not yet: the tick
	// delivers it again); Notice is that, kept as JSON with the row so that a post that failed is retried from the table.
	FiredAt  int64  `json:"fired_at,omitempty"`
	PostedAt int64  `json:"posted_at,omitempty"`
	Notice   string `json:"notice,omitempty"`
}

// ClockCancel removes the rows of a run that have not fired: of one kind and step (an empty one is any), but not those of the performer
// Keep. Fired: the rows that fired and were delivered go too (the chain is begun again).
type ClockCancel struct {
	Kind, Step, Keep string
	Fired            bool
}

// ClockCtx is what a firing reads, in the step that writes it: the run as TransitCtx gives it, the row, and the other rows of the run.
type ClockCtx struct {
	TransitCtx
	Clock  Clock
	Others []Clock
}

// ClockFiring is what a firing gives: the run's changes (events, the next state, rows to make or remove), a Hold (the row is not fired,
// it is due later: the quiet hours) and what must be said.
type ClockFiring struct {
	Transition
	Hold   int64
	Notice *Notice
}

// Notice is what a firing says, kept with the row until it is delivered. Way is `say` (a new post in the run's thread, whatever it holds: D41 of
// docs/decisions.md), `tell` (one new post in the thread that mentions all of To; `dm` is the name older rows kept), `stood` (what the run's
// stand says, then the card for the people who decide), `gocard` (order the go card now), `lapsed` (say it once, naming the requester, and close the card).
type Notice struct {
	Way   string   `json:"way"`
	Msg   string   `json:"msg,omitempty"`
	To    []string `json:"to,omitempty"` // account ids of the people to tell (a mention in the run's thread)
	Step  string   `json:"step,omitempty"`
	Cause string   `json:"cause,omitempty"`
	Card  string   `json:"card,omitempty"` // the card to close
	Sent  []string `json:"sent,omitempty"` // the recipients already told: a retry does not tell them again
	// Overdue is the step an overdue notice is about: the watchdog (D83) asks about it in the same pass, and its post names the overdue, so this one is not said.
	Overdue string `json:"overdue,omitempty"`
}

func (n *Notice) json() string {
	if n == nil {
		return ""
	}
	b, _ := json.Marshal(n)
	return string(b)
}

func noticeOf(row Clock) *Notice {
	if row.Notice == "" {
		return nil
	}
	var n Notice
	if json.Unmarshal([]byte(row.Notice), &n) != nil {
		return nil
	}
	return &n
}

// The causes a run stands for (design.md, Decision 25): its `stood` event names one.
const (
	CauseWindow = "window" // the not-after of a step passed with the step not started
	CauseReady  = "ready"  // the waiting chain of a ready step ended with no start
	CauseHolder = "holder" // the waiting chain of an overdue step ended with no mark
	CauseLoop   = "loop"   // the loop of a step reached its max: passes with no else and a person decides
)

// The extra state of a run that stands: not an end, a mark; the next mark returns the run to `running`.
const PhaseStood = "stood"

// defaultGoWithin is how long a go card can be pressed, and a run waits for it, when GoWithin is not set.
const defaultGoWithin = 30 * time.Minute

// clockSettings are the time settings of the plugin, with their defaults (design.md, "Settings added").
type clockSettings struct {
	RemindEvery, GoWithin, ReadyWait time.Duration
	TickEvery                        time.Duration
	Quiet                            Quiet
	remindWanted                     time.Duration // RemindEvery as the setting says it, before a short GoWithin cuts it
}

// lateForReminder says a reminder due at `due` would fall in the last tenth of the life of a card that lapses at `lapse` (or at its very death):
// it comes too late to be read and answered.
func (s clockSettings) lateForReminder(due, lapse int64) bool {
	return lapse > 0 && due >= lapse-int64(s.GoWithin/time.Second)/10
}

// forPlan is the settings for the runs of a plan: its `Go within:` is the life of its go card, in place of the GoWithin setting, and a
// reminder always comes inside that life — at RemindEvery, or at half the life when that is shorter.
func (s clockSettings) forPlan(plan *Plan) clockSettings {
	if plan != nil && plan.GoLife() > 0 {
		s.GoWithin = plan.GoLife()
	}
	s.RemindEvery = s.remindWanted
	if half := s.GoWithin / 2; s.RemindEvery > half && half >= time.Second {
		s.RemindEvery = half
	}
	return s
}

func parseDuration(s string, def time.Duration) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return d
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 { // a bare number is minutes
		return time.Duration(n) * time.Minute
	}
	return def
}

func (p *Plugin) clockSettings() clockSettings {
	c := p.settings()
	secs := 30
	if n, err := strconv.Atoi(strings.TrimSpace(c.TickSeconds)); err == nil && n > 0 {
		secs = n
	}
	goWithin := parseDuration(c.GoWithin, defaultGoWithin)
	if goWithin < time.Minute { // a card lives a minute at least: 500ms, 0 or 30s is a slip, not a wish
		goWithin = defaultGoWithin
	}
	goWithin = min(goWithin, maxCardTTL*time.Second) // and a week at most
	return clockSettings{remindWanted: parseDuration(c.RemindEvery, time.Hour), GoWithin: goWithin,
		ReadyWait: parseDuration(c.ReadyWait, 15*time.Minute), TickEvery: time.Duration(secs) * time.Second,
		Quiet: Quiet{From: c.QuietFrom, To: c.QuietTo, Zone: c.QuietZone}}.forPlan(nil)
}

// now is the time of the plugin: the server's, or the one a test sets. Every clock reads this and no other.
func (p *Plugin) now() time.Time {
	if p.clock != nil {
		return p.clock()
	}
	return time.Now()
}

// stalledAfter is how old the last tick may be before the page says the clocks stalled: three ticks, and never less than a minute.
func stalledAfter(tick time.Duration) int64 {
	d := 3 * tick
	if d < time.Minute {
		d = time.Minute
	}
	return int64(d / time.Second)
}

// closer is what a scheduled job gives back to stop it.
type closer = io.Closer
