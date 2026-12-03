package calendar

import (
	"fmt"
	"image/color"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/kahnwong/gcal-tui/internal/utils"
)

type Model struct {
	Events      []CalendarEvent
	StartDate   time.Time // Starting date (Monday for week view, specific date for today view)
	ColumnCount int       // Number of columns (1 for today, 7 for week)
	ColWidth    int       // Width of each column
}

func GetColorValue(name string) color.Color {
	switch name {
	case "aqua":
		return lipgloss.Color("#00FFFF")
	case "teal":
		return lipgloss.Color("#008080")
	case "green":
		return lipgloss.Color("#00FF00")
	case "red":
		return lipgloss.Color("#FF0000")
	default:
		return lipgloss.Color("#FFA500") // fallback color
	}
}

// Styles for rendering
var (
	EventStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Bold(true)
	EventStyleActive = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF0000")).Bold(true)
	EmptyStyle       = lipgloss.NewStyle().Background(lipgloss.Color("#222")).Foreground(lipgloss.Color("#888"))
	HeaderStyle      = lipgloss.NewStyle().
				Background(lipgloss.Color("#FFF")).
				Foreground(lipgloss.Color("#000")).
				Align(lipgloss.Center).
				Bold(true)
	TimeLabelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#0FF"))
	BorderStyle    = lipgloss.NewStyle().Border(lipgloss.HiddenBorder()).Padding(0, 1)
	SeparatorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#555"))
)

// NewModel creates a new calendar model with specified column count and width
func NewModel(columnCount int, colWidth int) Model {
	now := time.Now()
	var startDate time.Time

	if columnCount == 7 {
		// Week view: find Monday of current week
		offset := int(now.Weekday()) - 1
		if offset < 0 {
			offset = 6 // Sunday
		}
		startDate = now.AddDate(0, 0, -offset).Truncate(24 * time.Hour)
	} else {
		// Today view: use current date
		startDate = now.Truncate(24 * time.Hour)
	}

	events, err := FetchAllEvents(startDate)
	if err != nil {
		slog.Error("Error fetching events", "error", err)
		os.Exit(1)
	}
	return Model{
		Events:      events,
		StartDate:   startDate,
		ColumnCount: columnCount,
		ColWidth:    colWidth,
	}
}

// InitialModel creates a week view model (7 columns, 20 width) - for backward compatibility
func InitialModel() Model {
	return NewModel(7, 20)
}

// InitialTodayModel creates a today view model (1 column, 20 width) - for backward compatibility
func InitialTodayModel() Model {
	return NewModel(1, 20)
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "left":
			if m.ColumnCount == 7 {
				// Previous week
				m.StartDate = m.StartDate.AddDate(0, 0, -7)
			} else {
				// Previous day
				m.StartDate = m.StartDate.AddDate(0, 0, -1)
			}
			events, err := FetchAllEvents(m.StartDate)
			if err == nil {
				m.Events = events
			}
		case "right":
			if m.ColumnCount == 7 {
				// Next week
				m.StartDate = m.StartDate.AddDate(0, 0, 7)
			} else {
				// Next day
				m.StartDate = m.StartDate.AddDate(0, 0, 1)
			}
			events, err := FetchAllEvents(m.StartDate)
			if err == nil {
				m.Events = events
			}
		}
	}
	return m, nil
}

// eventRows stacks events without widening day columns and keeps every day aligned.
func (m Model) eventRows(label string, cells [][]CalendarEvent, now time.Time) []string {
	height := 1
	for _, events := range cells {
		height = max(height, len(events))
	}
	var rows []string
	for row := range height {
		parts := []string{TimeLabelStyle.Width(7).Render(label)}
		label = ""
		for d, events := range cells {
			cell := EmptyStyle.Width(m.ColWidth).Render("")
			if row < len(events) {
				e := events[row]
				cell = renderEvent(e, m.ColWidth, now)
			}
			parts = append(parts, cell)
			if d < len(cells)-1 {
				parts = append(parts, SeparatorStyle.Width(1).Render("│"))
			}
		}
		rows = append(rows, strings.Join(parts, ""))
	}
	return rows
}

func renderEvent(e CalendarEvent, width int, now time.Time) string {
	style := EventStyle
	if !e.AllDay && !now.Before(e.StartTime) && now.Before(e.EndTime) {
		style = EventStyleActive
	}
	title := strings.Join(strings.Fields(e.Title), " ")
	return style.Background(GetColorValue(e.Color)).Width(width).MaxWidth(width).MaxHeight(1).Render(title)
}

// timedRows reserves fixed lanes for each connected group of overlapping slots.
func (m Model) timedRows(start, end, now time.Time) []string {
	type block struct {
		event            CalendarEvent
		start, end, lane int
	}
	rows := make([]string, int(end.Sub(start)/(30*time.Minute)))
	for i := range rows {
		rows[i] = EmptyStyle.Width(m.ColWidth).Render("")
	}
	var blocks []block
	for _, e := range m.Events {
		if e.AllDay || !e.EndTime.After(e.StartTime) {
			continue
		}
		b := block{event: e, start: -1}
		for slot := range rows {
			t := start.Add(time.Duration(slot) * 30 * time.Minute)
			if e.StartTime.Before(t.Add(30*time.Minute)) && e.EndTime.After(t) {
				if b.start == -1 {
					b.start = slot
				}
				b.end = slot + 1
			}
		}
		if b.start != -1 {
			blocks = append(blocks, b)
		}
	}
	slices.SortFunc(blocks, func(a, b block) int {
		if c := a.event.StartTime.Compare(b.event.StartTime); c != 0 {
			return c
		}
		if c := b.event.EndTime.Compare(a.event.EndTime); c != 0 {
			return c
		}
		return strings.Compare(a.event.Title, b.event.Title)
	})
	for first := 0; first < len(blocks); {
		last, groupEnd := first, blocks[first].end
		var laneEnds []int
		for last < len(blocks) && blocks[last].start < groupEnd {
			b := &blocks[last]
			lane := 0
			for lane < len(laneEnds) && laneEnds[lane] > b.start {
				lane++
			}
			if lane == len(laneEnds) {
				laneEnds = append(laneEnds, b.end)
			} else {
				laneEnds[lane] = b.end
			}
			b.lane = lane
			groupEnd = max(groupEnd, b.end)
			last++
		}
		laneCount := min(len(laneEnds), max(1, (m.ColWidth+1)/2))
		available := m.ColWidth - laneCount + 1
		for slot := blocks[first].start; slot < groupEnd; slot++ {
			cells := make([]string, laneCount)
			for lane := range laneCount {
				width := (lane+1)*available/laneCount - lane*available/laneCount
				cells[lane] = EmptyStyle.Width(width).Render("")
				for _, b := range blocks[first:last] {
					if b.lane == lane && b.start <= slot && slot < b.end {
						e := b.event
						if slot != b.start {
							e.Title = ""
						}
						cells[lane] = renderEvent(e, width, now)
					}
				}
			}
			// shortcut: more lanes than terminal cells show +; widen the day to see every title.
			for _, b := range blocks[first:last] {
				if b.lane >= laneCount && b.start <= slot && slot < b.end {
					width := available - (laneCount-1)*available/laneCount
					cells[laneCount-1] = EmptyStyle.Width(width).Render("+")
				}
			}
			rows[slot] = strings.Join(cells, SeparatorStyle.Render("│"))
		}
		first = last
	}
	return rows
}

func (m Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true

	// Time slots: 8am to 12am, 30-minute intervals
	startHour, endHour := 8, 24
	days := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

	var headerParts []string
	headerParts = append(headerParts, TimeLabelStyle.Width(7).Render("")) // time label column for alignment

	for d := range m.ColumnCount {
		dayDate := m.StartDate.AddDate(0, 0, d)
		var dayLabel string
		if m.ColumnCount == 1 {
			dayLabel = dayDate.Format("Monday 01/02")
		} else {
			dayLabel = fmt.Sprintf("%s %02d/%02d", days[d], dayDate.Month(), dayDate.Day())
		}
		headerParts = append(headerParts, HeaderStyle.Width(m.ColWidth).Render(dayLabel))
		if d < m.ColumnCount-1 {
			headerParts = append(headerParts, SeparatorStyle.Width(1).Render("│"))
		}
	}

	var tableRows []string
	tableRows = append(tableRows, strings.Join(headerParts, ""))

	now := utils.GetNowLocalAdjusted()
	allDay := make([][]CalendarEvent, m.ColumnCount)
	for d := range m.ColumnCount {
		date := m.StartDate.AddDate(0, 0, d).Format(time.DateOnly)
		for _, e := range m.Events {
			if e.AllDay && date >= e.StartTime.Format(time.DateOnly) && date < e.EndTime.Format(time.DateOnly) {
				allDay[d] = append(allDay[d], e)
			}
		}
	}
	tableRows = append(tableRows, m.eventRows("All-day", allDay, now)...)

	timedDays := make([][]string, m.ColumnCount)
	for d := range m.ColumnCount {
		day := m.StartDate.AddDate(0, 0, d)
		timedDays[d] = m.timedRows(day.Add(time.Duration(startHour)*time.Hour), day.Add(time.Duration(endHour)*time.Hour), now)
	}

	// Time rows (30-minute intervals)
	for hour := startHour; hour < endHour; hour++ {
		for min := 0; min < 60; min += 30 {
			var timeLabel string
			if min == 0 {
				timeLabel = fmt.Sprintf("%02d:00", hour)
			} else {
				timeLabel = ""
			}

			parts := []string{TimeLabelStyle.Width(7).Render(timeLabel)}
			for d := range m.ColumnCount {
				parts = append(parts, timedDays[d][(hour-startHour)*2+min/30])
				if d < m.ColumnCount-1 {
					parts = append(parts, SeparatorStyle.Width(1).Render("│"))
				}
			}
			tableRows = append(tableRows, strings.Join(parts, ""))
		}
	}

	// Footer
	var footerText string
	if m.ColumnCount == 1 {
		footerText = "\n←/→: Prev/Next day   q: Quit\n"
	} else {
		footerText = "\n←/→: Prev/Next week   q: Quit\n"
	}

	v.SetContent(BorderStyle.Render(strings.Join(tableRows, "\n") + footerText))
	return v
}
