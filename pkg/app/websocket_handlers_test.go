package app

import (
	"testing"

	"github.com/indiefan/home_assistant_nanit/pkg/baby"
	"github.com/indiefan/home_assistant_nanit/pkg/client"
	"github.com/stretchr/testify/assert"
)

func reading(sensorType client.SensorType, valueMilli int32) *client.SensorData {
	return &client.SensorData{SensorType: &sensorType, ValueMilli: &valueMilli}
}

func TestProcessSensorDataKeepsValidReadings(t *testing.T) {
	manager := baby.NewStateManager()

	processSensorData("valid", []*client.SensorData{
		reading(client.SensorType_TEMPERATURE, 21500),
		reading(client.SensorType_HUMIDITY, 34000),
	}, manager)

	state := manager.GetBabyState("valid")
	assert.Equal(t, 21.5, state.GetTemperature())
	assert.Equal(t, 34.0, state.GetHumidity())
}

// A camera without a working sensor reports -1000 °C. That value must not
// replace the last valid reading.
func TestProcessSensorDataIgnoresOutOfRangeReadings(t *testing.T) {
	manager := baby.NewStateManager()

	processSensorData("sentinel", []*client.SensorData{
		reading(client.SensorType_TEMPERATURE, 21500),
		reading(client.SensorType_HUMIDITY, 34000),
	}, manager)

	processSensorData("sentinel", []*client.SensorData{
		reading(client.SensorType_TEMPERATURE, -1000000),
		reading(client.SensorType_HUMIDITY, -1000000),
	}, manager)

	state := manager.GetBabyState("sentinel")
	assert.Equal(t, 21.5, state.GetTemperature())
	assert.Equal(t, 34.0, state.GetHumidity())
}

func TestProcessSensorDataSkipsReadingsWithoutTypeOrValue(t *testing.T) {
	manager := baby.NewStateManager()
	temperature := client.SensorType_TEMPERATURE

	assert.NotPanics(t, func() {
		processSensorData("partial", []*client.SensorData{
			{},
			{SensorType: &temperature},
		}, manager)
	})

	assert.Nil(t, manager.GetBabyState("partial").TemperatureMilli)
}
