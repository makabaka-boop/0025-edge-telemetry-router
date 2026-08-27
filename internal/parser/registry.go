package parser

var parserDirectory = map[string]Parser{}

// TempSensorParser returns a fresh temp_sensor_v1 parser instance.
func TempSensorParser() Parser { return tempSensorParser{} }

// WaterMeterParser returns a fresh water_meter_v1 parser instance.
func WaterMeterParser() Parser { return waterMeterParser{} }

// AirQualityParser returns a fresh air_quality_v1 parser instance.
func AirQualityParser() Parser { return airQualityParser{} }

// PowerMeterParser returns a fresh power_meter_v1 parser instance.
func PowerMeterParser() Parser { return powerMeterParser{} }

// GPSTrackerParser returns a fresh gps_tracker_v1 parser instance.
func GPSTrackerParser() Parser { return gpsTrackerParser{} }
