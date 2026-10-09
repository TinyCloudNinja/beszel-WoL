package hub

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/henrygd/beszel/internal/hub/systems"
	"github.com/henrygd/beszel/internal/hub/wol"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// bindWolEvents validates Wake-on-LAN fields when systems are created or edited through the API.
func bindWolEvents(hub *Hub) {
	validate := func(e *core.RecordRequestEvent) error {
		if err := normalizeWolFields(e.Record); err != nil {
			return e.BadRequestError(err.Error(), err)
		}
		return e.Next()
	}
	hub.OnRecordCreateRequest("systems").BindFunc(validate)
	hub.OnRecordUpdateRequest("systems").BindFunc(validate)
}

// normalizeWolFields checks the MAC, broadcast and schedule fields and rewrites them in canonical form.
func normalizeWolFields(record *core.Record) error {
	mac, err := wol.NormalizeMAC(record.GetString("wolMac"))
	if err != nil {
		return err
	}
	broadcast, err := wol.NormalizeBroadcast(record.GetString("wolBroadcast"))
	if err != nil {
		return err
	}
	schedule, err := wolScheduleFromRecord(record)
	if err != nil {
		return errors.New("invalid wake schedule")
	}
	record.Set("wolMac", mac)
	record.Set("wolBroadcast", broadcast)
	if schedule == nil {
		record.Set("wolSchedule", nil)
		return nil
	}
	if err := schedule.Validate(); err != nil {
		return err
	}
	if schedule.Enabled && mac == "" {
		return errors.New("set a MAC address before enabling a wake schedule")
	}
	record.Set("wolSchedule", schedule)
	return nil
}

// wolScheduleFromRecord decodes the wolSchedule JSON field. It works whether the value
// is raw JSON loaded from the database or a Go value set on the record. Returns nil if unset.
func wolScheduleFromRecord(record *core.Record) (*wol.Schedule, error) {
	raw, err := json.Marshal(record.Get("wolSchedule"))
	if err != nil {
		return nil, err
	}
	if s := string(raw); s == "null" || s == `""` {
		return nil, nil
	}
	var schedule *wol.Schedule
	if err := json.Unmarshal(raw, &schedule); err != nil {
		return nil, err
	}
	return schedule, nil
}

// sendWol handles POST /api/beszel/wol. The body is {"system": "<id>"}.
func (h *Hub) sendWol(e *core.RequestEvent) error {
	var body struct {
		System string `json:"system"`
	}
	if err := e.BindBody(&body); err != nil || body.System == "" {
		return e.BadRequestError("Invalid system parameter", err)
	}
	// Read from the database rather than the system manager, so paused or offline systems can still be woken.
	record, err := e.App.FindRecordById("systems", body.System)
	if err != nil {
		return e.NotFoundError("", err)
	}
	sys := &systems.System{Id: record.Id}
	if !sys.HasUser(e.App, e.Auth) {
		return e.NotFoundError("", nil)
	}
	mac := record.GetString("wolMac")
	if mac == "" {
		return e.BadRequestError("No MAC address is set for this system", nil)
	}
	if err := wol.Send(mac, record.GetString("wolBroadcast")); err != nil {
		return e.InternalServerError("Failed to send magic packet", err)
	}
	h.markWolSent(record.Id, time.Now())
	h.Logger().Info("Sent Wake-on-LAN packet", "system", record.GetString("name"), "mac", mac)
	return e.JSON(http.StatusOK, map[string]any{"mac": mac})
}

// runWolSchedules sends a magic packet to each system whose wake schedule is due at now.
// The cron job calls it every minute with the current time.
func (h *Hub) runWolSchedules(now time.Time) {
	records, err := h.FindRecordsByFilter("systems", "wolMac != ''", "", -1, 0)
	if err != nil {
		h.Logger().Error("Failed to load wake schedules", "err", err)
		return
	}
	for _, record := range records {
		schedule, err := wolScheduleFromRecord(record)
		if err != nil || schedule == nil {
			continue
		}
		due, err := schedule.Due(now, record.GetDateTime("wolLastRun").Time())
		if err != nil {
			h.Logger().Warn("Invalid wake schedule", "system", record.GetString("name"), "err", err)
			continue
		}
		if !due {
			continue
		}
		mac := record.GetString("wolMac")
		if err := wol.Send(mac, record.GetString("wolBroadcast")); err != nil {
			h.Logger().Warn("Failed to send scheduled Wake-on-LAN packet", "system", record.GetString("name"), "err", err)
			continue
		}
		h.markWolSent(record.Id, now)
		h.Logger().Info("Sent scheduled Wake-on-LAN packet", "system", record.GetString("name"), "mac", mac)
	}
}

// markWolSent stores the time of the last magic packet. It writes directly to the database so
// that the system status hooks don't run on every scheduled wake.
func (h *Hub) markWolSent(systemID string, at time.Time) {
	_, err := h.DB().NewQuery("UPDATE systems SET wolLastRun = {:time} WHERE id = {:id}").
		Bind(dbx.Params{"time": at.UTC().Format(types.DefaultDateLayout), "id": systemID}).
		Execute()
	if err != nil {
		h.Logger().Warn("Failed to record Wake-on-LAN time", "system", systemID, "err", err)
	}
}
