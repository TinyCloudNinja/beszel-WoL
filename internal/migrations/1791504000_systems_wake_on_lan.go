package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("systems")
		if err != nil {
			return err
		}
		collection.Fields.Add(
			&core.TextField{Name: "wolMac", Max: 17},
			&core.TextField{Name: "wolBroadcast", Max: 15},
			&core.JSONField{Name: "wolSchedule"},
			&core.DateField{Name: "wolLastRun"},
		)
		return app.Save(collection)
	}, func(app core.App) error {
		collection, err := app.FindCollectionByNameOrId("systems")
		if err != nil {
			return err
		}
		collection.Fields.RemoveByName("wolMac")
		collection.Fields.RemoveByName("wolBroadcast")
		collection.Fields.RemoveByName("wolSchedule")
		collection.Fields.RemoveByName("wolLastRun")
		return app.Save(collection)
	})
}
