package app

import (
	"sync"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/indiefan/home_assistant_nanit/pkg/client"
	"github.com/rs/zerolog/log"
)

// A camera without a working sensor sends its out-of-range value with every update, several a minute. Each
// baby's sensor is warned about once, and again only after it has sent a valid reading in between.
var outOfRangeWarned sync.Map

func warnOutOfRange(babyUID string, sensor string, valueMilli int32) {
	if _, warned := outOfRangeWarned.LoadOrStore(babyUID+"/"+sensor, true); !warned {
		log.Warn().Int32("valueMilli", valueMilli).Str("babyUID", babyUID).Msgf("Ignoring out-of-range %v readings until a valid one arrives", sensor)
	}
}

func processSensorData(babyUID string, sensorData []*client.SensorData, stateManager *baby.StateManager) {
	// Parse sensor update
	stateUpdate := baby.State{}
	for _, sensorDataSet := range sensorData {
		// A reading without its type or its value is left out. Reading
		// such a field without a check ended the program.
		if sensorDataSet.SensorType == nil {
			continue
		}

		switch *sensorDataSet.SensorType {
		case client.SensorType_TEMPERATURE:
			if sensorDataSet.ValueMilli == nil {
				continue
			}
			// Nanit reports -1000000 (-1000 °C) as an invalid-reading
			// sentinel. Ignore physically impossible values (valid room range
			// -20..60 °C) so we don't publish garbage.
			if v := *sensorDataSet.ValueMilli; v > -20000 && v < 60000 {
				stateUpdate.SetTemperatureMilli(v)
				outOfRangeWarned.Delete(babyUID + "/temperature")
			} else {
				warnOutOfRange(babyUID, "temperature", v)
			}
		case client.SensorType_HUMIDITY:
			if sensorDataSet.ValueMilli == nil {
				continue
			}
			if v := *sensorDataSet.ValueMilli; v >= 0 && v <= 100000 {
				stateUpdate.SetHumidityMilli(v)
				outOfRangeWarned.Delete(babyUID + "/humidity")
			} else {
				warnOutOfRange(babyUID, "humidity", v)
			}
		case client.SensorType_NIGHT:
			if sensorDataSet.Value != nil {
				stateUpdate.SetIsNight(*sensorDataSet.Value == 1)
			}
		}
	}

	stateManager.Update(babyUID, stateUpdate)
}

func processLight(babyUID string, control *client.Control, stateManager *baby.StateManager) {
	if control.NightLight != nil {
		stateUpdate := baby.State{}
		stateUpdate.SetNightLight(*control.NightLight == client.Control_LIGHT_ON)
		stateManager.Update(babyUID, stateUpdate)
	}
}

func sendLightCommand(nightLightState bool, conn *client.WebsocketConnection) {
	nightLight := client.Control_LIGHT_OFF
	if nightLightState {
		nightLight = client.Control_LIGHT_ON
	}
	conn.SendRequest(client.RequestType_PUT_CONTROL, &client.Request{
		Control: &client.Control{
			NightLight: &nightLight,
		},
	})
}

func processStandby(babyUID string, settings *client.Settings, stateManager *baby.StateManager) {
	if settings.SleepMode != nil {
		stateUpdate := baby.State{}
		stateUpdate.SetStandby(*settings.SleepMode)
		stateManager.Update(babyUID, stateUpdate)
	}
}

func sendStandbyCommand(standbyState bool, conn *client.WebsocketConnection) {
	conn.SendRequest(client.RequestType_PUT_SETTINGS, &client.Request{
		Settings: &client.Settings{
			SleepMode: &standbyState,
		},
	})
}
