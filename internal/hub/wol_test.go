//go:build testing

package hub

import (
	"testing"
	"time"

	"github.com/henrygd/beszel/internal/hub/wol"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
)

func TestNormalizeWolFields(t *testing.T) {
	hub, testApp, err := createTestHub(t)
	require.NoError(t, err)
	defer cleanupTestHub(hub, testApp)
	collection, err := testApp.FindCollectionByNameOrId("systems")
	require.NoError(t, err)

	newRecord := func(fields map[string]any) *core.Record {
		record := core.NewRecord(collection)
		record.Load(fields)
		return record
	}
	schedule := map[string]any{"enabled": true, "time": "07:30", "days": []int{1, 5}, "tz": "Europe/Berlin"}

	t.Run("normalizes MAC, broadcast and schedule", func(t *testing.T) {
		record := newRecord(map[string]any{
			"wolMac": "aa-bb-cc-dd-ee-ff", "wolBroadcast": " 192.168.1.255 ", "wolSchedule": schedule,
		})
		require.NoError(t, normalizeWolFields(record))
		require.Equal(t, "AA:BB:CC:DD:EE:FF", record.GetString("wolMac"))
		require.Equal(t, "192.168.1.255", record.GetString("wolBroadcast"))
		got, err := wolScheduleFromRecord(record)
		require.NoError(t, err)
		require.Equal(t, &wol.Schedule{Enabled: true, Time: "07:30", Days: []int{1, 5}, TZ: "Europe/Berlin"}, got)
	})

	t.Run("no schedule stores null", func(t *testing.T) {
		record := newRecord(map[string]any{"wolMac": "AA:BB:CC:DD:EE:FF"})
		require.NoError(t, normalizeWolFields(record))
		got, err := wolScheduleFromRecord(record)
		require.NoError(t, err)
		require.Nil(t, got)
	})

	t.Run("rejects invalid values", func(t *testing.T) {
		cases := map[string]map[string]any{
			"bad MAC":                {"wolMac": "not-a-mac"},
			"bad broadcast":          {"wolMac": "AA:BB:CC:DD:EE:FF", "wolBroadcast": "fe80::1"},
			"schedule without MAC":   {"wolSchedule": schedule},
			"unpadded schedule time": {"wolMac": "AA:BB:CC:DD:EE:FF", "wolSchedule": map[string]any{"enabled": true, "time": "7:30", "days": []int{1}, "tz": "UTC"}},
			"unknown time zone":      {"wolMac": "AA:BB:CC:DD:EE:FF", "wolSchedule": map[string]any{"enabled": true, "time": "07:30", "days": []int{1}, "tz": "Mars/Base"}},
		}
		for name, fields := range cases {
			t.Run(name, func(t *testing.T) {
				require.Error(t, normalizeWolFields(newRecord(fields)))
			})
		}
	})
}

func TestRunWolSchedulesSendsDueSystemOnce(t *testing.T) {
	hub, testApp, err := createTestHub(t)
	require.NoError(t, err)
	defer cleanupTestHub(hub, testApp)

	// Monday 2026-10-12 07:30 in Berlin
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	at := time.Date(2026, 10, 12, 7, 30, 0, 0, berlin)
	// broadcast to loopback so the test sends nothing onto a real LAN
	due, err := createTestRecord(hub, "systems", map[string]any{
		"name": "due", "host": "127.0.0.1", "port": "45876", "status": "paused",
		"wolMac": "AA:BB:CC:DD:EE:FF", "wolBroadcast": "127.0.0.1",
		"wolSchedule": map[string]any{"enabled": true, "time": "07:30", "days": []int{1}, "tz": "Europe/Berlin"},
	})
	require.NoError(t, err)
	disabled, err := createTestRecord(hub, "systems", map[string]any{
		"name": "disabled", "host": "127.0.0.1", "port": "45876", "status": "paused",
		"wolMac": "AA:BB:CC:DD:EE:01", "wolBroadcast": "127.0.0.1",
		"wolSchedule": map[string]any{"enabled": false, "time": "07:30", "days": []int{1}, "tz": "Europe/Berlin"},
	})
	require.NoError(t, err)

	reload := func(id string) time.Time {
		record, err := testApp.FindRecordById("systems", id)
		require.NoError(t, err)
		return record.GetDateTime("wolLastRun").Time()
	}

	hub.runWolSchedules(at)
	require.True(t, reload(due.Id).Equal(at), "due system should record the send time")
	require.True(t, reload(disabled.Id).IsZero(), "disabled schedule should not send")

	// a later tick in the same minute must not send again, so the stored time stays the same
	hub.runWolSchedules(at.Add(30 * time.Second))
	require.True(t, reload(due.Id).Equal(at), "same-minute tick should be ignored")

	// the next day's wake is not due on Monday
	hub.runWolSchedules(at.Add(24 * time.Hour))
	require.True(t, reload(due.Id).Equal(at), "Tuesday should not be due")
}
