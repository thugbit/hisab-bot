package bot

import (
	"strings"
	"time"

	"github.com/thugbit/hisab-bot/internal/jalali"
)

// statusText is the `/hisab` manager card. It deliberately carries no card
// numbers and no token: it is read in a chat window and ends up in
// screenshots. Counts come from the store, never from the members file.
func (b *Bot) statusText() string {
	now := b.now().In(b.cfg.Location)
	members := b.snapshot()

	var sb strings.Builder
	sb.WriteString("ℹ️ Hisab Bot — " + b.cfg.Version + "\n\n")
	sb.WriteString("📅 " + jalali.FormatTime(now) + " • " + twoDigits(now.Hour()) + ":" +
		twoDigits(now.Minute()) + " (" + faWeekday(now.Weekday()) + ")\n\n")

	sb.WriteString("اعضا (" + itoa(len(members)) + "):\n")
	for _, m := range members {
		sb.WriteString("  • " + m.DisplayName)
		if m.CardStatus == "needs_review" {
			sb.WriteString(" ⚠️")
		} else if m.CardStatus == "missing" {
			sb.WriteString(" ⚠️ بدون کارت")
		}
		sb.WriteString("\n")
	}

	sb.WriteString("\n")
	sb.WriteString("یادآوری: " + faWeekday(b.cfg.ReminderWeek) + " ساعت " +
		twoDigits(b.cfg.ReminderHour) + ":" + twoDigits(b.cfg.ReminderMin) + "\n")
	sb.WriteString("نگهداری: " + itoa(b.cfg.RetainDays) + " روز\n")
	sb.WriteString("سقف پیام: " + itoa(b.cfg.RatePerMin) + " در دقیقه\n")
	sb.WriteString("لاگ: " + b.cfg.LogPath + "\n\n")
	sb.WriteString("برای خواندن دوبارهٔ members.json: /hisab reload")
	return sb.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// dayKey is a stable calendar-day id in t's own location, so two ticks that
// belong to the same Tehran date produce the same key.
func dayKey(t time.Time) int {
	y, m, d := t.Date()
	return y*10000 + int(m)*100 + d
}

// faWeekday maps a Gregorian weekday onto its Persian name.
func faWeekday(w time.Weekday) string {
	switch w {
	case time.Sunday:
		return "یکشنبه"
	case time.Monday:
		return "دوشنبه"
	case time.Tuesday:
		return "سه‌شنبه"
	case time.Wednesday:
		return "چهارشنبه"
	case time.Thursday:
		return "پنجشنبه"
	case time.Friday:
		return "جمعه"
	default:
		return "شنبه"
	}
}
