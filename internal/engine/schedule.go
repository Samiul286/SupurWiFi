package engine

import (
        "encoding/json"
        "errors"
        "strings"
        "time"
)

// Win is one weekly window: days are canonical sat..fri keys.
type Win struct {
        Days []string `json:"days"`
        From string   `json:"from"`
        To   string   `json:"to"`
}

// Canonical day order — the week starts Saturday (WORDER).
var dayKeys = []string{"sat", "sun", "mon", "tue", "wed", "thu", "fri"}

// DayIndex maps a day key to its Saturday-first index (sat=0 … fri=6).
func DayIndex(key string) int {
        for i, k := range dayKeys {
                if k == key {
                        return i
                }
        }
        return -1
}

// GoWeekdayOfIndex converts a Saturday-first index to time.Weekday.
func GoWeekdayOfIndex(i int) time.Weekday {
        // Saturday-first index 0 == time.Saturday(6)
        return time.Weekday((i + 6) % 7)
}

func parseHM(s string) (int, bool) {
        parts := strings.Split(s, ":")
        if len(parts) != 2 {
                return 0, false
        }
        h, m := 0, 0
        if _, err := time.ParseDuration(s + "m"); err != nil {
                return 0, false
        }
        if n, err := parseInt(parts[0]); err == nil {
                h = n
        }
        if n, err := parseInt(parts[1]); err == nil {
                m = n
        }
        if s == "24:00" {
                return 24 * 60, true
        }
        if h < 0 || h > 24 || m < 0 || m > 59 {
                return 0, false
        }
        return h*60 + m, true
}

func parseInt(s string) (int, error) {
        n := 0
        if s == "" {
                return 0, errors.New("empty")
        }
        for _, c := range s {
                if c < '0' || c > '9' {
                        return 0, errors.New("digit")
                }
                n = n*10 + int(c-'0')
        }
        return n, nil
}

// ParseSchedule decodes stored schedule JSON ([]Win, null or empty = always open).
func ParseSchedule(raw string) []Win {
        if raw == "" || raw == "null" || raw == "[]" {
                return nil
        }
        var wins []Win
        if err := json.Unmarshal([]byte(raw), &wins); err != nil {
                return nil
        }
        if len(wins) == 0 {
                return nil
        }
        return wins
}

// WinSlice adapts to the store type without import cycles.
func WinsOf(raw string) []Win { return ParseSchedule(raw) }

type winMinutes struct {
        days map[int]bool
        from int // minutes from midnight
        to   int // minutes from midnight, unfolded: to <= from means it spans midnight
}

func normalize(wins []Win) []winMinutes {
        var out []winMinutes
        for _, w := range wins {
                from, okFrom := parseHM(w.From)
                to, okTo := parseHM(w.To)
                if !okFrom || !okTo {
                        continue
                }
                wm := winMinutes{days: map[int]bool{}, from: from, to: to}
                for _, d := range w.Days {
                        if i := DayIndex(strings.ToLower(d)); i >= 0 {
                                wm.days[i] = true
                        }
                }
                if len(wm.days) > 0 {
                        out = append(out, wm)
                }
        }
        return out
}

// Open reports whether the schedule admits at t (entity-local).
func Open(wins []Win, t time.Time) bool {
        wms := normalize(wins)
        if len(wms) == 0 {
                return true
        }
        dayIdx := (int(t.Weekday()) + 1) % 7 // time.Weekday Sunday=0 → Saturday-first
        minutes := t.Hour()*60 + t.Minute()
        for _, w := range wms {
                if w.from < w.to { // same-day window
                        if w.days[dayIdx] && minutes >= w.from && minutes < w.to {
                                return true
                        }
                } else { // spans midnight ("to" <= "from")
                        if w.days[dayIdx] && minutes >= w.from {
                                return true
                        }
                        prev := (dayIdx + 6) % 7
                        if w.days[prev] && minutes < w.to {
                                return true
                        }
                }
        }
        return false
}

// NextOpen returns the next moment after t at which the schedule opens.
func NextOpen(wins []Win, t time.Time) time.Time {
        wms := normalize(wins)
        if len(wms) == 0 {
                return t
        }
        // walk forward minute by minute (bounded, max 8 days)
        for i := 1; i <= 8*24*60; i++ {
                candidate := t.Add(time.Duration(i) * time.Minute)
                if Open(wins, candidate) {
                        return candidate
                }
        }
        return t
}

// NextClose returns the next moment after t at which the schedule closes
// (only meaningful while open).
func NextClose(wins []Win, t time.Time) time.Time {
        wms := normalize(wins)
        if len(wms) == 0 {
                return time.Time{}
        }
        for i := 1; i <= 8*24*60; i++ {
                candidate := t.Add(time.Duration(i) * time.Minute)
                if !Open(wins, candidate) {
                        return candidate
                }
        }
        return time.Time{}
}

// ScheduleSummary renders the window list for payloads.
type scheduleWinJSON struct {
        Days []string `json:"days"`
        From string    `json:"from"`
        To   string    `json:"to"`
}

// PayloadSchedule converts stored schedule JSON to the wire shape.
func PayloadSchedule(raw string) []scheduleWinJSON {
        wins := ParseSchedule(raw)
        if len(wins) == 0 {
                return nil
        }
        out := make([]scheduleWinJSON, 0, len(wins))
        for _, w := range wins {
                out = append(out, scheduleWinJSON{Days: w.Days, From: w.From, To: w.To})
        }
        return out
}

func jsonMarshalRaw(v any) ([]byte, error) { return json.Marshal(v) }
