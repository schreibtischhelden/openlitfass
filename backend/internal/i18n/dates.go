package i18n

import (
	"fmt"
	"time"
)

var (
	weekdayKeys = [7]string{
		"backend.weekday.sunday", "backend.weekday.monday", "backend.weekday.tuesday", "backend.weekday.wednesday",
		"backend.weekday.thursday", "backend.weekday.friday", "backend.weekday.saturday",
	}
	weekdayShortKeys = [7]string{
		"backend.weekdayShort.sunday", "backend.weekdayShort.monday", "backend.weekdayShort.tuesday", "backend.weekdayShort.wednesday",
		"backend.weekdayShort.thursday", "backend.weekdayShort.friday", "backend.weekdayShort.saturday",
	}
	monthKeys = [12]string{
		"backend.month.january", "backend.month.february", "backend.month.march", "backend.month.april",
		"backend.month.may", "backend.month.june", "backend.month.july", "backend.month.august",
		"backend.month.september", "backend.month.october", "backend.month.november", "backend.month.december",
	}
)

// WeekdayShort is the short name of a weekday: "Mo".
func (c *Catalogue) WeekdayShort(d time.Weekday) string { return c.T(weekdayShortKeys[d]) }

// Month is the name of a month: "März".
func (c *Catalogue) Month(m time.Month) string { return c.T(monthKeys[m-1]) }

// LongDate writes a day out: "Samstag, 21. November 2026".
func (c *Catalogue) LongDate(d time.Time) string {
	return c.T("backend.date.long", "weekday", c.T(weekdayKeys[d.Weekday()]), "day", d.Day(), "month", c.Month(d.Month()), "year", d.Year())
}

// ShortDate is a day without its year: "Sa 21.11.".
func (c *Catalogue) ShortDate(d time.Time) string {
	return c.T("backend.date.short", "weekday", c.WeekdayShort(d.Weekday()), "day", d.Day(), "month", int(d.Month()))
}

// DayShort is a day within its month: "Sa 21.".
func (c *Catalogue) DayShort(d time.Time) string {
	return c.T("backend.date.weekdayAndDay", "weekday", c.WeekdayShort(d.Weekday()), "day", d.Day())
}

// NumericDate is a day in digits: "01.03.2027".
func (c *Catalogue) NumericDate(d time.Time) string {
	return c.T("backend.date.numeric", "day", fmt.Sprintf("%02d", d.Day()), "month", fmt.Sprintf("%02d", int(d.Month())), "year", d.Year())
}

// DateAndTime is a point in time: "01.03.2027, 09:30".
func (c *Catalogue) DateAndTime(d time.Time) string {
	return c.T("backend.date.andTime", "date", c.NumericDate(d), "time", d.Format("15:04"))
}
