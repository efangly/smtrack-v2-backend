// Package config reads the same environment variables, with the same defaults,
// as src/config/configuration.ts.
package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port string
	// CORSOrigins empty = every origin.
	CORSOrigins []string
	DatabaseURL string
	RedisURL    string
	RabbitMQURL string

	MQTT      MQTT
	RabbitMQ  RabbitMQ
	Archive   S3
	Device    S3
	Firmware  S3
	Telemetry Telemetry
	JWTSecret string
	DeviceJWT string
	// GuestTenantID is the demo tenant GUEST may read. Empty = GUEST is refused.
	GuestTenantID       string
	PushEnabled         bool
	FirmwareMaxFileSize int64
}

type MQTT struct {
	BrokerURL, Username, Password string
	// ClientID is unique per replica, or the broker disconnects them in turns.
	ClientID string
	// SharedGroup splits messages between replicas; "none" turns sharing off.
	SharedGroup                       string
	CleanSession                      bool
	LogTopic, NotificationTopicPrefix string
}

type RabbitMQ struct {
	DeviceOnlineQueue, LogQueue, FCMQueue string
	PrefetchCount                         int
}

type S3 struct {
	Endpoint, AccessKey, SecretKey, Bucket, Region string
	ForcePathStyle                                 bool
}

type Telemetry struct {
	ServiceName, ServiceVersion, Environment, LogLevel string
	// OTLPEndpoint empty = OpenTelemetry stays off.
	OTLPEndpoint string
}

// LoadDotEnv reads .env if there is one; real environment variables win.
func LoadDotEnv() { _ = godotenv.Load() }

func Load() Config {
	instance := env("MQTT_INSTANCE_ID", env("HOSTNAME", strconv.Itoa(os.Getpid())))
	cfg := Config{
		Port:        env("PORT", "3000"),
		CORSOrigins: list(os.Getenv("CORS_ORIGIN")),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		RedisURL:    env("REDIS_URL", "redis://localhost:6379"),
		RabbitMQURL: env("RABBITMQ_URL", "amqp://localhost:5672"),
		MQTT: MQTT{
			BrokerURL:               env("MQTT_BROKER_URL", "mqtt://localhost:1883"),
			Username:                os.Getenv("MQTT_USERNAME"),
			Password:                os.Getenv("MQTT_PASSWORD"),
			ClientID:                env("MQTT_CLIENT_ID", "nestjs-iot-service") + "-" + instance,
			CleanSession:            os.Getenv("MQTT_CLEAN_SESSION") != "false",
			SharedGroup:             env("MQTT_SHARED_GROUP", "smtrack-ingest"),
			LogTopic:                env("MQTT_LOG_TOPIC", "devices/+/log"),
			NotificationTopicPrefix: env("MQTT_NOTIFICATION_TOPIC_PREFIX", "notification"),
		},
		RabbitMQ: RabbitMQ{
			DeviceOnlineQueue: env("RABBITMQ_DEVICE_ONLINE_QUEUE", "device_online_queue"),
			LogQueue:          env("RABBITMQ_LOG_QUEUE", "log_queue"),
			FCMQueue:          env("RABBITMQ_FCM_QUEUE", "fcm_notification_queue"),
			PrefetchCount:     positiveInt(os.Getenv("RABBITMQ_PREFETCH_COUNT"), 1),
		},
		Telemetry: Telemetry{
			ServiceName:    env("OTEL_SERVICE_NAME", "smtrack-backend"),
			ServiceVersion: env("SERVICE_VERSION", "0.1.0"),
			Environment:    env("NODE_ENV", "development"),
			LogLevel:       env("LOG_LEVEL", "info"),
			OTLPEndpoint:   os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		},
		JWTSecret:           os.Getenv("JWT_SECRET"),
		DeviceJWT:           os.Getenv("DEVICE_SECRET"),
		GuestTenantID:       strings.TrimSpace(os.Getenv("GUEST_TENANT_ID")),
		PushEnabled:         os.Getenv("NOTIFICATION_PUSH_ENABLED") != "false",
		FirmwareMaxFileSize: int64(positiveInt(os.Getenv("FIRMWARE_MAX_FILE_SIZE"), 100<<20)),
	}

	cfg.Archive = S3{
		Endpoint:       os.Getenv("ARCHIVE_S3_ENDPOINT"),
		AccessKey:      os.Getenv("ARCHIVE_S3_ACCESS_KEY"),
		SecretKey:      os.Getenv("ARCHIVE_S3_SECRET_KEY"),
		Bucket:         env("ARCHIVE_S3_BUCKET", "smtrack-log-archive"),
		Region:         env("ARCHIVE_S3_REGION", "us-east-1"),
		ForcePathStyle: os.Getenv("ARCHIVE_S3_FORCE_PATH_STYLE") == "true",
	}
	cfg.Device = s3Like("DEVICE_S3_", "smtrack-device-images", cfg.Archive)
	cfg.Firmware = s3Like("FIRMWARE_S3_", "smtrack-firmware", cfg.Archive)
	return cfg
}

// s3Like falls back to the archive store's settings, except for the bucket.
func s3Like(prefix, bucket string, base S3) S3 {
	s := S3{
		Endpoint:       env(prefix+"ENDPOINT", base.Endpoint),
		AccessKey:      env(prefix+"ACCESS_KEY", base.AccessKey),
		SecretKey:      env(prefix+"SECRET_KEY", base.SecretKey),
		Bucket:         env(prefix+"BUCKET", bucket),
		Region:         env(prefix+"REGION", base.Region),
		ForcePathStyle: base.ForcePathStyle,
	}
	if v, ok := os.LookupEnv(prefix + "FORCE_PATH_STYLE"); ok {
		s.ForcePathStyle = v == "true"
	}
	return s
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func list(v string) []string {
	var out []string
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func positiveInt(v string, fallback int) int {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return fallback
}
