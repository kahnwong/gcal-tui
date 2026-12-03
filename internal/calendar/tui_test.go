package calendar

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"google.golang.org/api/calendar/v3"
)

func TestParseAllDayEvents(t *testing.T) {
	for _, tt := range []struct {
		name, start, end string
		wantError        bool
	}{
		{"multi-day", "2026-02-01", "2026-02-04", false},
		{"invalid start", "bad", "2026-02-04", true},
		{"invalid end", "2026-02-01", "bad", true},
		{"empty end", "2026-02-01", "", true},
		{"empty interval", "2026-02-01", "2026-02-01", true},
		{"reversed interval", "2026-02-04", "2026-02-01", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			events, err := ParseCalendars("green", &calendar.Events{Items: []*calendar.Event{{
				Summary: "Holiday",
				Start:   &calendar.EventDateTime{Date: tt.start},
				End:     &calendar.EventDateTime{Date: tt.end},
			}}})
			if tt.wantError {
				if err == nil {
					t.Fatal("expected invalid date error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e := events[0]
			if !e.AllDay || e.StartTime.Format(time.DateOnly) != tt.start || e.EndTime.Format(time.DateOnly) != tt.end || e.Color != "green" {
				t.Fatalf("unexpected all-day event: %+v", e)
			}
		})
	}
}

func TestViewOverlappingAndAllDayEvents(t *testing.T) {
	start := time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC)
	for _, columns := range []int{1, 7} {
		m := Model{StartDate: start, ColumnCount: columns, ColWidth: 20, Events: []CalendarEvent{
			{Title: "First", StartTime: start.Add(9 * time.Hour), EndTime: start.Add(10 * time.Hour)},
			{Title: "Second", StartTime: start.Add(9 * time.Hour), EndTime: start.Add(10 * time.Hour)},
			{Title: "Short", StartTime: start.Add(9*time.Hour + 10*time.Minute), EndTime: start.Add(9*time.Hour + 20*time.Minute)},
			{Title: "Early", StartTime: start.Add(7 * time.Hour), EndTime: start.Add(9 * time.Hour)},
			{Title: "Off-grid", StartTime: start.Add(11*time.Hour + 10*time.Minute), EndTime: start.Add(12 * time.Hour)},
			{Title: "Adjacent", StartTime: start.Add(10 * time.Hour), EndTime: start.Add(10*time.Hour + 30*time.Minute)},
			{Title: "Holiday", AllDay: true, StartTime: start.AddDate(0, 0, -1), EndTime: start.AddDate(0, 0, 2)},
			{Title: "Birthday", AllDay: true, StartTime: start, EndTime: start.AddDate(0, 0, 1)},
			{Title: "Expired", AllDay: true, StartTime: start.AddDate(0, 0, -1), EndTime: start},
		}}
		content := m.View().Content
		for title, want := range map[string]int{"First": 1, "Second": 1, "Short": 1, "Early": 1, "Off-grid": 1, "Adjacent": 1, "Holiday": min(columns, 2), "Birthday": 1, "Expired": 0} {
			if got := strings.Count(content, title); got != want {
				t.Errorf("%d columns: %s appears %d times, want %d", columns, title, got, want)
			}
		}
		if strings.Index(content, "Holiday") > strings.Index(content, "08:00") {
			t.Error("all-day events must appear above the time grid")
		}
	}
}

func TestTimedRowsOverlapLanes(t *testing.T) {
	start := time.Date(2026, 2, 2, 8, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	// Deliberately unsorted: the later event must still occupy the right lane.
	m := Model{ColWidth: 20, Events: []CalendarEvent{
		{Title: "Foo", StartTime: at(330), EndTime: at(360)},
		{Title: "Inspect", StartTime: at(300), EndTime: at(360)},
		{Title: "Next", StartTime: at(360), EndTime: at(390)},
	}}
	rows := m.timedRows(start, at(960), start)
	if len(rows) != 32 {
		t.Fatalf("overlap changed time grid height: %d", len(rows))
	}
	for _, row := range rows {
		if lipgloss.Width(row) != m.ColWidth || strings.Contains(row, "\n") {
			t.Fatalf("bad row width: %q", row)
		}
	}
	for _, tt := range []struct {
		slot, column int
		title        string
	}{{10, 0, "Inspect"}, {11, 10, "Foo"}, {12, 0, "Next"}} {
		index := strings.Index(rows[tt.slot], tt.title)
		if index < 0 || lipgloss.Width(rows[tt.slot][:index]) != tt.column {
			t.Errorf("%s not at slot %d column %d: %q", tt.title, tt.slot, tt.column, rows[tt.slot])
		}
		if strings.Count(strings.Join(rows, "\n"), tt.title) != 1 {
			t.Errorf("%s title repeated", tt.title)
		}
	}
	if !strings.Contains(rows[10], "│") || !strings.Contains(rows[11], "│") || strings.Contains(rows[12], "│") {
		t.Error("overlap lanes must remain fixed until both events end, then return to full width")
	}
}

func TestTimedRowsReuseLanes(t *testing.T) {
	start := time.Date(2026, 2, 2, 8, 0, 0, 0, time.UTC)
	m := Model{ColWidth: 20, Events: []CalendarEvent{
		{Title: "Long", StartTime: start, EndTime: start.Add(2 * time.Hour)},
		{Title: "First", StartTime: start, EndTime: start.Add(time.Hour)},
		{Title: "Second", StartTime: start.Add(time.Hour), EndTime: start.Add(2 * time.Hour)},
	}}
	rows := m.timedRows(start, start.Add(3*time.Hour), start)
	for slot, title := range map[int]string{0: "First", 2: "Second"} {
		index := strings.Index(rows[slot], title)
		if index < 0 || lipgloss.Width(rows[slot][:index]) != 10 {
			t.Errorf("%s should reuse the right lane: %q", title, rows[slot])
		}
	}
	m.ColWidth = 1
	for _, row := range m.timedRows(start, start.Add(3*time.Hour), start) {
		if lipgloss.Width(row) != 1 {
			t.Errorf("narrow column overflow: %q", row)
		}
	}
}

func TestEventRowsAlignment(t *testing.T) {
	m := Model{ColumnCount: 2, ColWidth: 12}
	rows := m.eventRows("09:00", [][]CalendarEvent{
		{{Title: "界界界界界界界界"}, {Title: "Second\nmeeting"}},
		{{Title: "Other"}},
	}, time.Now())
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	for _, row := range rows {
		if !utf8.ValidString(row) || strings.Contains(row, "\n") || lipgloss.Width(row) != 7+12+1+12 {
			t.Errorf("misaligned or invalid row: %q (width %d)", row, lipgloss.Width(row))
		}
	}
}
