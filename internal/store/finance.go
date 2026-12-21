package store

import (
	"errors"
	"time"
)

// FinanceEntry is a manual income/expense record.
type FinanceEntry struct {
	ID         string `json:"id"`
	Direction  string `json:"direction"`
	Category   string `json:"category"`
	AmountMinor int   `json:"amount_minor"`
	Day        string `json:"day"`
	Note       string `json:"note"`
	CreatedAt  int64  `json:"created_at"`
}

// RecurringCost is a fixed monthly expense.
type RecurringCost struct {
	ID          string  `json:"id"`
	Category    string  `json:"category"`
	Name        string  `json:"name"`
	AmountMinor int     `json:"amount_minor"`
	StartsOn    string  `json:"starts_on"`
	EndsOn      *string `json:"ends_on,omitempty"`
	CreatedAt   int64   `json:"-"`
}

// RecurringJSON is the wire shape (verified live).
type RecurringJSON struct {
	ID          string  `json:"id"`
	Category    string  `json:"category"`
	Name        string  `json:"name"`
	AmountMinor int     `json:"amount_minor"`
	StartsOn    string  `json:"starts_on"`
	EndsOn      *string `json:"ends_on,omitempty"`
	CreatedAt   string  `json:"created_at"`
}

// Expense categories from the dashboard form.
var ExpenseCategories = map[string]bool{
	"internet": true, "landline": true, "repair": true, "system": true,
	"printing": true, "hardware": true, "other": true,
}

// ListFinanceEntries returns the last 90 days of entries (day-desc, verified live).
func (s *Store) ListFinanceEntries(now time.Time) ([]FinanceEntry, error) {
	since := now.AddDate(0, 0, -90).Format("2006-01-02")
	rows, err := s.Core.Query(`select id, direction, category, amount_minor, day, note, created_at from finance_entry
		where deleted = 0 and day >= ? order by day desc, created_at, rowid`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FinanceEntry{}
	for rows.Next() {
		var e FinanceEntry
		if err := rows.Scan(&e.ID, &e.Direction, &e.Category, &e.AmountMinor, &e.Day, &e.Note, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CreateFinanceEntry records an income or expense.
func (s *Store) CreateFinanceEntry(direction, category string, amountMinor int, day, note string, now time.Time) (string, error) {
	if direction != "income" && direction != "expense" {
		return "", errors.New("invalid_direction")
	}
	if amountMinor <= 0 {
		return "", errors.New("invalid_amount")
	}
	if day == "" {
		day = now.Format("2006-01-02")
	}
	id := UUID()
	_, err := s.Core.Exec(`insert into finance_entry(id, direction, category, amount_minor, day, note, created_at, deleted)
		values (?, ?, ?, ?, ?, ?, ?, 0)`, id, direction, category, amountMinor, day, note, now.Unix())
	return id, err
}

// DeleteFinanceEntry soft-deletes an entry.
func (s *Store) DeleteFinanceEntry(id string) error {
	res, err := s.Core.Exec(`update finance_entry set deleted = 1 where id = ? and deleted = 0`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRecurring returns fixed monthly costs.
func (s *Store) ListRecurring() ([]RecurringCost, error) {
	rows, err := s.Core.Query(`select id, category, name, amount_minor, starts_on, ends_on, created_at from recurring_cost order by created_at desc, rowid desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RecurringCost{}
	for rows.Next() {
		var r RecurringCost
		if err := rows.Scan(&r.ID, &r.Category, &r.Name, &r.AmountMinor, &r.StartsOn, &r.EndsOn, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CreateRecurring adds a fixed monthly expense.
func (s *Store) CreateRecurring(category string, amountMinor int, startsOn string, now time.Time) (string, error) {
	if amountMinor <= 0 {
		return "", errors.New("invalid_amount")
	}
	if startsOn == "" {
		startsOn = now.Format("2006-01-02")
	}
	id := UUID()
	_, err := s.Core.Exec(`insert into recurring_cost(id, category, name, amount_minor, starts_on, ends_on, created_at)
		values (?, ?, '', ?, ?, null, ?)`, id, category, amountMinor, startsOn, now.Unix())
	return id, err
}

// EndRecurring stops a cost from a given day (past amounts stay counted).
func (s *Store) EndRecurring(id, endsOn string) error {
	res, err := s.Core.Exec(`update recurring_cost set ends_on = ? where id = ? and ends_on is null`, endsOn, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
