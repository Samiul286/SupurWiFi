package admin

import (
        "fmt"
        "net/http"
        "sort"
        "strconv"
        "time"

        "bago/internal/store"
)

// dailyRow is one day of the usage time series.
type dailyRow struct {
        Day            string `json:"day"`
        DownloadBytes  int64  `json:"download_bytes"`
        UploadBytes    int64  `json:"upload_bytes"`
        Sessions       int    `json:"sessions"`
        CardsActivated int    `json:"cards_activated"`
        RevenueMinor   int    `json:"revenue_minor"`
}

type moneyDailyRow struct {
        Day          string `json:"day"`
        IncomeMinor  int    `json:"income_minor"`
        ExpenseMinor int    `json:"expense_minor"`
}

type moneyBlock struct {
        CardsMinor          int64            `json:"cards_minor"`
        SubscriptionsMinor   int64            `json:"subscriptions_minor"`
        OtherIncomeMinor    int64            `json:"other_income_minor"`
        IncomeMinor         int64            `json:"income_minor"`
        ExpensesMinor       int64            `json:"expenses_minor"`
        FixedMinor          int64            `json:"fixed_minor"`
        ProfitMinor         int64            `json:"profit_minor"`
        PrevIncomeMinor     int64            `json:"prev_income_minor"`
        PrevExpensesMinor   int64            `json:"prev_expenses_minor"`
        PrevProfitMinor     int64            `json:"prev_profit_minor"`
        ExpensesByCategory  []categoryRow    `json:"expenses_by_category"`
        Daily               []moneyDailyRow  `json:"daily"`
}

type categoryRow struct {
        Category    string `json:"category"`
        AmountMinor int64  `json:"amount_minor"`
}

type topRow struct {
        ID   string `json:"id"`
        Kind string `json:"kind"`
        Name string `json:"name"`
        Note string `json:"note"`
        Bytes int64 `json:"bytes"`
}

type packageStatRow struct {
        ID             int    `json:"id"`
        Name           string `json:"name"`
        CardsActivated int    `json:"cards_activated"`
        RevenueMinor   int    `json:"revenue_minor"`
        Bytes          int64  `json:"bytes"`
}

type reportJSON struct {
        From                 string           `json:"from"`
        To                   string           `json:"to"`
        Days                 int              `json:"days"`
        DownloadBytes        int64            `json:"download_bytes"`
        UploadBytes          int64            `json:"upload_bytes"`
        PrevDownloadBytes    int64            `json:"prev_download_bytes"`
        PrevUploadBytes      int64            `json:"prev_upload_bytes"`
        Users                int              `json:"users"`
        PrevUsers            int              `json:"prev_users"`
        Sessions             int              `json:"sessions"`
        PrevSessions         int              `json:"prev_sessions"`
        CardsActivated       int              `json:"cards_activated"`
        PrevCardsActivated   int              `json:"prev_cards_activated"`
        RevenueMinor         int64            `json:"revenue_minor"`
        PrevRevenueMinor     int64            `json:"prev_revenue_minor"`
        Daily                []dailyRow       `json:"daily"`
        Heat                 [][]int          `json:"heat"`
        VoucherUsers         int              `json:"voucher_users"`
        CustomerUsers        int              `json:"customer_users"`
        Top                  []topRow         `json:"top"`
        Packages             []packageStatRow `json:"packages"`
        Money                moneyBlock       `json:"money"`
}

// statsOverview is the home tiles payload (days[0] = today, descending).
func (s *Server) statsOverview(w http.ResponseWriter, r *http.Request) {
        days := 7
        if v, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && v > 0 && v <= 90 {
                days = v
        }
        loc := s.Engine.Entity().Location()
        now := time.Now().In(loc)
        today := now.Format("2006-01-02")
        type overviewDay struct {
                Day              string `json:"day"`
                Bytes            int64  `json:"bytes"`
                CardsActivated   int    `json:"cards_activated"`
                CardsRevenueMinor int64 `json:"cards_revenue_minor"`
        }
        out := []overviewDay{}
        for i := 0; i < days; i++ {
                day := now.AddDate(0, 0, -i).Format("2006-01-02")
                var bytes, revenue int64
                var cards int
                rows, _ := s.Engine.Store.UsageBetween(day, day)
                for _, u := range rows {
                        bytes += u.Down + u.Up
                }
                _ = s.Engine.Store.Core.QueryRow(`select count(*), coalesce(sum(price_minor), 0) from voucher
                        where deleted = 0 and punched_at is not null and date(punched_at, 'unixepoch', 'localtime') = ?`, day).Scan(&cards, &revenue)
                _ = today
                out = append(out, overviewDay{Day: day, Bytes: bytes, CardsActivated: cards, CardsRevenueMinor: revenue})
        }
        writeJSON(w, http.StatusOK, map[string]any{
                "active_sessions": s.Engine.ActiveSessionsCount(),
                "currency":        s.Engine.Entity().Currency,
                "days":            out,
        })
}

// statsReport implements the §14 formulas (verified against live output).
func (s *Server) statsReport(w http.ResponseWriter, r *http.Request) {
        period := r.URL.Query().Get("period")
        loc := s.Engine.Entity().Location()
        now := time.Now().In(loc)
        today := now.Format("2006-01-02")

        var from time.Time
        switch period {
        case "today":
                from = now
        case "7d":
                from = now.AddDate(0, 0, -6)
        case "30d":
                from = now.AddDate(0, 0, -29)
        case "month":
                from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
        default:
                from = now.AddDate(0, 0, -6)
        }
        days := int(now.Sub(from).Hours()/24) + 1
        prevTo := from.AddDate(0, 0, -1)
        prevFrom := prevTo.AddDate(0, 0, -(days - 1))
        fromDay, toDay := from.Format("2006-01-02"), today
        prevFromDay, prevToDay := prevFrom.Format("2006-01-02"), prevTo.Format("2006-01-02")

        st := s.Engine.Store
        report := reportJSON{From: fromDay, To: toDay, Days: days}

        // usage rows
        usage, _ := st.UsageBetween(fromDay, toDay)
        prevUsage, _ := st.UsageBetween(prevFromDay, prevToDay)
        byDay := map[string]*dailyRow{}
        byPrincipal := map[string]int64{}
        byPackage := map[int]*packageStatRow{}
        users := map[string]bool{}
        for _, u := range usage {
                d := byDay[u.Day]
                if d == nil {
                        d = &dailyRow{Day: u.Day}
                        byDay[u.Day] = d
                }
                d.DownloadBytes += u.Down
                d.UploadBytes += u.Up
                report.DownloadBytes += u.Down
                report.UploadBytes += u.Up
                key := u.Kind + ":" + u.PrincipalID
                byPrincipal[key] += u.Down + u.Up
                users[key] = true
                if u.PackageID != nil {
                        p := byPackage[*u.PackageID]
                        if p == nil {
                                p = &packageStatRow{ID: *u.PackageID}
                                byPackage[*u.PackageID] = p
                        }
                        p.Bytes += u.Down + u.Up
                }
                switch u.Kind {
                case "voucher":
                        report.VoucherUsers++
                case "customer":
                        report.CustomerUsers++
                }
        }
        report.Users = len(users)

        var prevUsersSet = map[string]bool{}
        for _, u := range prevUsage {
                report.PrevDownloadBytes += u.Down
                report.PrevUploadBytes += u.Up
                prevUsersSet[u.Kind+":"+u.PrincipalID] = true
        }
        report.PrevUsers = len(prevUsersSet)

        // sessions + heat + cards (unix-day windows in the entity timezone)
        fromUnix := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc).Unix()
        toUnix := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, loc).Unix()
        prevFromUnix := time.Date(prevFrom.Year(), prevFrom.Month(), prevFrom.Day(), 0, 0, 0, 0, loc).Unix()
        prevToUnix := time.Date(prevTo.Year(), prevTo.Month(), prevTo.Day(), 23, 59, 59, 0, loc).Unix()

        heat := make([][]int, 7)
        for i := range heat {
                heat[i] = make([]int, 24)
        }
        rows, _ := st.Runtime.Query(`select started_at, principal_kind, principal_id from session where started_at between ? and ?`, fromUnix, toUnix)
        for rows.Next() {
                var ts int64
                var kind, id string
                _ = rows.Scan(&ts, &kind, &id)
                report.Sessions++
                local := time.Unix(ts, 0).In(loc)
                heat[int(local.Weekday())][local.Hour()]++
                d := byDay[local.Format("2006-01-02")]
                if d == nil {
                        d = &dailyRow{Day: local.Format("2006-01-02")}
                        byDay[local.Format("2006-01-02")] = d
                }
                d.Sessions++
        }
        rows.Close()
        _ = st.Runtime.QueryRow(`select count(*) from session where started_at between ? and ?`, prevFromUnix, prevToUnix).Scan(&report.PrevSessions)
        report.Heat = heat

        // card activations (revenue = card price on the activation day)
        cardRows, _ := st.Core.Query(`select package_id, price_minor, punched_at from voucher
                where deleted = 0 and punched_at is not null and punched_at between ? and ?`, fromUnix, toUnix)
        for cardRows.Next() {
                var pkgID, price, punched int64
                _ = cardRows.Scan(&pkgID, &price, &punched)
                report.CardsActivated++
                report.RevenueMinor += price
                day := time.Unix(punched, 0).In(loc).Format("2006-01-02")
                d := byDay[day]
                if d == nil {
                        d = &dailyRow{Day: day}
                        byDay[day] = d
                }
                d.CardsActivated++
                d.RevenueMinor += int(price)
                p := byPackage[int(pkgID)]
                if p == nil {
                        p = &packageStatRow{ID: int(pkgID)}
                        byPackage[int(pkgID)] = p
                }
                p.CardsActivated++
                p.RevenueMinor += int(price)
        }
        cardRows.Close()
        _ = st.Core.QueryRow(`select count(*), coalesce(sum(price_minor), 0) from voucher
                where deleted = 0 and punched_at is not null and punched_at between ? and ?`, prevFromUnix, prevToUnix).Scan(&report.PrevCardsActivated, &report.PrevRevenueMinor)

        // money: cards + priced grants + other income; expenses + fixed spread
        report.Money = moneyBlock{Daily: []moneyDailyRow{}, ExpensesByCategory: []categoryRow{}}
        var grantIncome int64
        _ = st.Core.QueryRow(`select coalesce(sum(price_minor), 0) from quota_grant
                where deleted = 0 and price_minor > 0 and starts_at between ? and ?`, fromUnix, toUnix).Scan(&grantIncome)
        var prevGrantIncome int64
        _ = st.Core.QueryRow(`select coalesce(sum(price_minor), 0) from quota_grant
                where deleted = 0 and price_minor > 0 and starts_at between ? and ?`, prevFromUnix, prevToUnix).Scan(&prevGrantIncome)
        var otherIncome, prevOtherIncome int64
        _ = st.Core.QueryRow(`select coalesce(sum(amount_minor), 0) from finance_entry
                where deleted = 0 and direction = 'income' and day between ? and ?`, fromDay, toDay).Scan(&otherIncome)
        _ = st.Core.QueryRow(`select coalesce(sum(amount_minor), 0) from finance_entry
                where deleted = 0 and direction = 'income' and day between ? and ?`, prevFromDay, prevToDay).Scan(&prevOtherIncome)

        report.Money.CardsMinor = report.RevenueMinor
        report.Money.SubscriptionsMinor = grantIncome
        report.Money.OtherIncomeMinor = otherIncome
        report.Money.IncomeMinor = report.RevenueMinor + grantIncome + otherIncome

        // verified live quirks of the shipped engine:
        //   - the current-period fixed KPI sums the rounded per-day shares
        //   - the previous period and the category breakdown use the rounded
        //     range share (amount × days ÷ days-in-month)
        recurring, _ := st.ListRecurring()
        manualNow, _ := s.manualInRange(fromDay, toDay)
        fixedNow := perDayFixed(recurring, fromDay, toDay)
        report.Money.ExpensesMinor = manualNow + fixedNow
        report.Money.FixedMinor = fixedNow
        report.Money.ProfitMinor = report.Money.IncomeMinor - report.Money.ExpensesMinor

        manualPrev, _ := s.manualInRange(prevFromDay, prevToDay)
        prevFixed := fixedInRange(recurring, prevFromDay, prevToDay, nil)
        report.Money.PrevExpensesMinor = manualPrev + prevFixed
        report.Money.PrevIncomeMinor = report.PrevRevenueMinor + prevGrantIncome + prevOtherIncome
        report.Money.PrevProfitMinor = report.Money.PrevIncomeMinor - report.Money.PrevExpensesMinor

        // money daily + expenses by category
        moneyByDay := map[string]*moneyDailyRow{}
        catTotals := map[string]int64{}
        entryRows, _ := st.Core.Query(`select day, direction, category, amount_minor from finance_entry
                where deleted = 0 and day between ? and ?`, fromDay, toDay)
        for entryRows.Next() {
                var day, direction, category string
                var amount int64
                _ = entryRows.Scan(&day, &direction, &category, &amount)
                m := moneyByDay[day]
                if m == nil {
                        m = &moneyDailyRow{Day: day}
                        moneyByDay[day] = m
                }
                if direction == "income" {
                        m.IncomeMinor += int(amount)
                } else {
                        m.ExpenseMinor += int(amount)
                        catTotals[category] += amount
                }
        }
        entryRows.Close()
        revenueByDay := map[string]int64{}
        grantByDay := map[string]int64{}
        gRows, _ := st.Core.Query(`select punched_at, price_minor from voucher where deleted = 0 and punched_at is not null and punched_at between ? and ?`, fromUnix, toUnix)
        for gRows.Next() {
                var ts, price int64
                _ = gRows.Scan(&ts, &price)
                revenueByDay[time.Unix(ts, 0).In(loc).Format("2006-01-02")] += price
        }
        gRows.Close()
        gRows2, _ := st.Core.Query(`select starts_at, price_minor from quota_grant where deleted = 0 and price_minor > 0 and starts_at between ? and ?`, fromUnix, toUnix)
        for gRows2.Next() {
                var ts, price int64
                _ = gRows2.Scan(&ts, &price)
                grantByDay[time.Unix(ts, 0).In(loc).Format("2006-01-02")] += price
        }
        gRows2.Close()
        fixedByDay := s.fixedSpreadByDay(fromDay, toDay)

        for i := 0; i < days; i++ {
                day := from.AddDate(0, 0, i).Format("2006-01-02")
                m := moneyByDay[day]
                if m == nil {
                        m = &moneyDailyRow{Day: day}
                }
                m.IncomeMinor += int(revenueByDay[day] + grantByDay[day])
                m.ExpenseMinor += int(fixedByDay[day])
                report.Money.Daily = append(report.Money.Daily, *m)
        }
        // verified live: the category breakdown uses the rounded range spread
        fixedInRange(recurring, fromDay, toDay, catTotals)
        cats := make([]string, 0, len(catTotals))
        for cat := range catTotals {
                cats = append(cats, cat)
        }
        sort.Slice(cats, func(i, j int) bool { return catTotals[cats[i]] > catTotals[cats[j]] })
        for _, cat := range cats {
                report.Money.ExpensesByCategory = append(report.Money.ExpensesByCategory, categoryRow{Category: cat, AmountMinor: catTotals[cat]})
        }

        // packages + top users
        for id, p := range byPackage {
                if pkg, err := st.PackageByID(id); err == nil {
                        p.Name = pkg.Name
                }
                report.Packages = append(report.Packages, *p)
        }
        for key, bytes := range byPrincipal {
                parts := splitKey(key)
                row := topRow{ID: parts[1], Kind: parts[0], Bytes: bytes}
                switch parts[0] {
                case "voucher":
                        if v, err := st.VoucherByID(parts[1]); err == nil {
                                row.Name = v.Label
                                row.Note = "voucher"
                        }
                case "customer":
                        if c, err := st.CustomerByID(parts[1]); err == nil {
                                row.Name = customerName(c)
                                row.Note = "@" + c.Username
                        }
                }
                report.Top = append(report.Top, row)
        }
        // daily series: one row per day in the range, zero-filled (verified live)
        for i := 0; i < days; i++ {
                day := from.AddDate(0, 0, i).Format("2006-01-02")
                d := byDay[day]
                if d == nil {
                        d = &dailyRow{Day: day}
                }
                report.Daily = append(report.Daily, *d)
        }
        if report.Daily == nil {
                report.Daily = []dailyRow{}
        }
        if report.Top == nil {
                report.Top = []topRow{}
        }
        if report.Packages == nil {
                report.Packages = []packageStatRow{}
        }

        writeJSON(w, http.StatusOK, map[string]any{"currency": s.Engine.Entity().Currency, "report": report})
}

// manualInRange sums manual expenses of a range.
func (s *Server) manualInRange(fromDay, toDay string) (int64, error) {
        var manual int64
        err := s.Engine.Store.Core.QueryRow(`select coalesce(sum(amount_minor), 0) from finance_entry
                where deleted = 0 and direction = 'expense' and day between ? and ?`, fromDay, toDay).Scan(&manual)
        return manual, err
}

// perDayFixed sums the rounded per-day shares (current-period KPI).
func perDayFixed(recurring []store.RecurringCost, fromDay, toDay string) int64 {
        var total int64
        from, _ := time.Parse("2006-01-02", fromDay)
        to, _ := time.Parse("2006-01-02", toDay)
        for _, rc := range recurring {
                for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
                        day := d.Format("2006-01-02")
                        if rc.StartsOn > day {
                                continue
                        }
                        if rc.EndsOn != nil && *rc.EndsOn < day {
                                continue
                        }
                        total += spreadAmount(int64(rc.AmountMinor), day)
                }
        }
        return total
}

// fixedInRange computes the fixed-cost spread of a range:
// round(amount × days-in-range ÷ days-in-month) per month bucket
// (verified live: 45000×7/31 → 10161, 45000×1/31 → 1452).
func fixedInRange(recurring []store.RecurringCost, fromDay, toDay string, byCat map[string]int64) int64 {
        from, err := time.Parse("2006-01-02", fromDay)
        if err != nil {
                return 0
        }
        to, _ := time.Parse("2006-01-02", toDay)
        monthDays := map[string]int{}
        for _, rc := range recurring {
                for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
                        day := d.Format("2006-01-02")
                        if rc.StartsOn > day {
                                continue
                        }
                        if rc.EndsOn != nil && *rc.EndsOn < day {
                                continue
                        }
                        monthDays[d.Format("2006-01")]++
                }
        }
        var total int64
        for month, days := range monthDays {
                var year, mon int
                fmt.Sscanf(month, "%d-%d", &year, &mon)
                dim := time.Date(year, time.Month(mon+1), 0, 0, 0, 0, 0, time.UTC).Day()
                for _, rc := range recurring {
                        share := (int64(rc.AmountMinor)*int64(days) + int64(dim)/2) / int64(dim)
                        total += share
                        if byCat != nil {
                                byCat[rc.Category] += share
                        }
                }
        }
        return total
}

// spreadAmount spreads a monthly cost over the days of its month
// (money.daily rows use the rounded per-day share: 45000/31 → 1452).
func spreadAmount(amountMinor int64, day string) int64 {
        t, _ := time.Parse("2006-01-02", day)
        daysInMonth := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
        return (amountMinor + int64(daysInMonth)/2) / int64(daysInMonth)
}

// fixedSpreadByDay maps each day to its total fixed-cost spread.
func (s *Server) fixedSpreadByDay(fromDay, toDay string) map[string]int64 {
        out := map[string]int64{}
        recurring, _ := s.Engine.Store.ListRecurring()
        from, _ := time.Parse("2006-01-02", fromDay)
        to, _ := time.Parse("2006-01-02", toDay)
        for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
                day := d.Format("2006-01-02")
                for _, rc := range recurring {
                        if rc.StartsOn > day {
                                continue
                        }
                        if rc.EndsOn != nil && *rc.EndsOn < day {
                                continue
                        }
                        out[day] += spreadAmount(int64(rc.AmountMinor), day)
                }
        }
        return out
}

func customerName(c *store.Customer) string {
        if c.DisplayName != nil && *c.DisplayName != "" {
                return *c.DisplayName
        }
        return c.Username
}

func splitKey(key string) [2]string {
        for i := 0; i < len(key); i++ {
                if key[i] == ':' {
                        return [2]string{key[:i], key[i+1:]}
                }
        }
        return [2]string{"", key}
}
