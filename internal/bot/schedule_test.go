package bot

import (
	"testing"
	"time"
)

func TestNextReminder(t *testing.T) {
	loc := time.FixedZone("Tehran", 3*3600+1800)
	b := &Bot{cfg: Config{Location: loc, ReminderWeek: time.Friday, ReminderHour: 18}}
	cases := map[string]string{
		"2026-11-29 17:00": "2026-12-04 18:00", // Sunday → Friday
		"2026-12-04 17:59": "2026-12-04 18:00", // Friday before
		"2026-12-04 18:00": "2026-12-11 18:00", // exactly at → next week
	}
	for in, want := range cases {
		now, _ := time.ParseInLocation("2006-01-02 15:04", in, loc)
		if got := b.nextReminder(now).Format("2006-01-02 15:04"); got != want {
			t.Errorf("next(%s) = %s, want %s", in, got, want)
		}
	}
}
