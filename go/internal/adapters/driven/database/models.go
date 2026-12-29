// Code generated once from prisma/schema.prisma; maintained by hand from here on.
//
// No field carries a `default` tag on purpose: GORM would then skip false and 0
// on insert. Defaults the application relies on are set by the code that
// creates the row. schema_test.go checks these against the migrated database.
//
// Field names and types match core/domain, so a row converts to its entity.

package database

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type DevicesRow struct {
	Id           string    `gorm:"column:id;primaryKey"`
	Serial       *string   `gorm:"column:serial"`
	StaticName   string    `gorm:"column:static_name"`
	TenantId     *string   `gorm:"column:tenant_id"`
	DepartmentId string    `gorm:"column:department_id"`
	Name         *string   `gorm:"column:name"`
	Status       bool      `gorm:"column:status"`
	Seq          int       `gorm:"column:seq"`
	Location     *string   `gorm:"column:location"`
	Position     *string   `gorm:"column:position"`
	PositionPic  *string   `gorm:"column:position_pic"`
	Remark       *string   `gorm:"column:remark"`
	Online       bool      `gorm:"column:online"`
	Tag          *string   `gorm:"column:tag"`
	CreateAt     time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt     time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (DevicesRow) TableName() string { return "devices" }

type HardwareRow struct {
	Id          string     `gorm:"column:id;primaryKey"`
	Serial      string     `gorm:"column:serial"`
	Firmware    string     `gorm:"column:firmware"`
	Token       *string    `gorm:"column:token"`
	InstallDate *time.Time `gorm:"column:install_date"`
	CreateAt    time.Time  `gorm:"column:create_at;autoCreateTime"`
	UpdateAt    time.Time  `gorm:"column:update_at;autoUpdateTime"`
}

func (HardwareRow) TableName() string { return "hardware" }

type DeviceAssignmentsRow struct {
	Id        string     `gorm:"column:id;primaryKey"`
	DeviceId  string     `gorm:"column:device_id"`
	Serial    string     `gorm:"column:serial"`
	StartedAt time.Time  `gorm:"column:started_at"`
	EndedAt   *time.Time `gorm:"column:ended_at"`
	Reason    *string    `gorm:"column:reason"`
	CreateAt  time.Time  `gorm:"column:create_at;autoCreateTime"`
	UpdateAt  time.Time  `gorm:"column:update_at;autoUpdateTime"`
}

func (DeviceAssignmentsRow) TableName() string { return "device_assignments" }

type ProbesRow struct {
	Id                    string    `gorm:"column:id;primaryKey"`
	DeviceId              string    `gorm:"column:device_id"`
	Name                  *string   `gorm:"column:name"`
	Type                  *string   `gorm:"column:type"`
	Channel               string    `gorm:"column:channel"`
	TempMin               float64   `gorm:"column:temp_min"`
	TempMax               float64   `gorm:"column:temp_max"`
	HumiMin               float64   `gorm:"column:humi_min"`
	HumiMax               float64   `gorm:"column:humi_max"`
	TempAdj               float64   `gorm:"column:temp_adj"`
	HumiAdj               float64   `gorm:"column:humi_adj"`
	StampTime             *string   `gorm:"column:stamp_time"`
	DoorQty               int       `gorm:"column:door_qty"`
	Position              *string   `gorm:"column:position"`
	MuteAlarmDuration     *string   `gorm:"column:mute_alarm_duration"`
	DoorSound             bool      `gorm:"column:door_sound"`
	DoorAlarmTime         *string   `gorm:"column:door_alarm_time"`
	MuteDoorAlarmDuration *string   `gorm:"column:mute_door_alarm_duration"`
	NotiDelay             int       `gorm:"column:noti_delay"`
	NotiToNormal          bool      `gorm:"column:noti_to_normal"`
	NotiMobile            bool      `gorm:"column:noti_mobile"`
	NotiRepeat            int       `gorm:"column:noti_repeat"`
	FirstDay              string    `gorm:"column:first_day"`
	SecondDay             string    `gorm:"column:second_day"`
	ThirdDay              string    `gorm:"column:third_day"`
	FirstTime             *string   `gorm:"column:first_time"`
	SecondTime            *string   `gorm:"column:second_time"`
	ThirdTime             *string   `gorm:"column:third_time"`
	CreateAt              time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt              time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (ProbesRow) TableName() string { return "probes" }

type ConfigsRow struct {
	Id         string    `gorm:"column:id;primaryKey"`
	DeviceId   string    `gorm:"column:device_id"`
	Dhcp       bool      `gorm:"column:dhcp"`
	Ip         *string   `gorm:"column:ip"`
	Mac        *string   `gorm:"column:mac"`
	Subnet     *string   `gorm:"column:subnet"`
	Gateway    *string   `gorm:"column:gateway"`
	Dns        *string   `gorm:"column:dns"`
	DhcpEth    *bool     `gorm:"column:dhcp_eth"`
	IpEth      *string   `gorm:"column:ip_eth"`
	MacEth     *string   `gorm:"column:mac_eth"`
	SubnetEth  *string   `gorm:"column:subnet_eth"`
	GatewayEth *string   `gorm:"column:gateway_eth"`
	DnsEth     *string   `gorm:"column:dns_eth"`
	Ssid       *string   `gorm:"column:ssid"`
	Password   *string   `gorm:"column:password"`
	SimSP      *string   `gorm:"column:sim_sp"`
	Email1     *string   `gorm:"column:email1"`
	Email2     *string   `gorm:"column:email2"`
	Email3     *string   `gorm:"column:email3"`
	HardReset  *string   `gorm:"column:hard_reset"`
	CreateAt   time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt   time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (ConfigsRow) TableName() string { return "configs" }

type RepairsRow struct {
	Id             string    `gorm:"column:id;primaryKey"`
	Seq            int       `gorm:"column:seq;->"`
	Serial         string    `gorm:"column:serial"`
	DevName        *string   `gorm:"column:dev_name"`
	Info           *string   `gorm:"column:info"`
	Info1          *string   `gorm:"column:info1"`
	Info2          *string   `gorm:"column:info2"`
	Address        *string   `gorm:"column:address"`
	Ward           *string   `gorm:"column:ward"`
	Detail         *string   `gorm:"column:detail"`
	Phone          *string   `gorm:"column:phone"`
	Status         *string   `gorm:"column:status"`
	WarrantyStatus *string   `gorm:"column:warranty_status"`
	Remark         *string   `gorm:"column:remark"`
	CreateAt       time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt       time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (RepairsRow) TableName() string { return "repairs" }

type WarrantiesRow struct {
	Id              string    `gorm:"column:id;primaryKey"`
	Serial          string    `gorm:"column:serial"`
	DevName         *string   `gorm:"column:dev_name"`
	Product         *string   `gorm:"column:product"`
	Model           *string   `gorm:"column:model"`
	InstallDate     *string   `gorm:"column:install_date"`
	CustomerName    *string   `gorm:"column:customer_name"`
	CustomerAddress *string   `gorm:"column:customer_address"`
	SaleDepartment  *string   `gorm:"column:sale_department"`
	Invoice         *string   `gorm:"column:invoice"`
	Expire          time.Time `gorm:"column:expire"`
	Status          bool      `gorm:"column:status"`
	Note            *string   `gorm:"column:note"`
	CreateAt        time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt        time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (WarrantiesRow) TableName() string { return "warranties" }

type LogDaysRow struct {
	Id              string    `gorm:"column:id;primaryKey"`
	Serial          string    `gorm:"column:serial"`
	Temp            float64   `gorm:"column:temp"`
	TempDisplay     float64   `gorm:"column:temp_display"`
	Humidity        float64   `gorm:"column:humidity"`
	HumidityDisplay float64   `gorm:"column:humidity_display"`
	SendTime        time.Time `gorm:"column:send_time"`
	Plug            bool      `gorm:"column:plug"`
	Door1           bool      `gorm:"column:door1"`
	Door2           bool      `gorm:"column:door2"`
	Door3           bool      `gorm:"column:door3"`
	Internet        bool      `gorm:"column:internet"`
	Probe           string    `gorm:"column:probe"`
	Battery         int       `gorm:"column:battery"`
	TempInternal    *float64  `gorm:"column:temp_internal"`
	ExtMemory       bool      `gorm:"column:ext_memory"`
	DeviceId        *string   `gorm:"column:device_id"`
	ProbeId         *string   `gorm:"column:probe_id"`
	CreateAt        time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt        time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (LogDaysRow) TableName() string { return "log_days" }

type NotificationsRow struct {
	Id           string     `gorm:"column:id;primaryKey"`
	Serial       string     `gorm:"column:serial"`
	Message      string     `gorm:"column:message"`
	Detail       string     `gorm:"column:detail"`
	Status       bool       `gorm:"column:status"`
	DeliveredSse bool       `gorm:"column:delivered_sse"`
	DeliveredFcm bool       `gorm:"column:delivered_fcm"`
	IsRead       bool       `gorm:"column:is_read"`
	ReadAt       *time.Time `gorm:"column:read_at"`
	Category     string     `gorm:"column:category"`
	Severity     string     `gorm:"column:severity"`
	DeviceId     *string    `gorm:"column:device_id"`
	ProbeId      *string    `gorm:"column:probe_id"`
	Probe        *string    `gorm:"column:probe"`
	SourceId     *string    `gorm:"column:source_id"`
	CreateAt     time.Time  `gorm:"column:create_at;autoCreateTime"`
	UpdateAt     time.Time  `gorm:"column:update_at;autoUpdateTime"`
}

func (NotificationsRow) TableName() string { return "notifications" }

type LogDayArchiveRow struct {
	Id              string    `gorm:"column:id;primaryKey"`
	Serial          string    `gorm:"column:serial"`
	Temp            float64   `gorm:"column:temp"`
	TempDisplay     float64   `gorm:"column:temp_display"`
	Humidity        float64   `gorm:"column:humidity"`
	HumidityDisplay float64   `gorm:"column:humidity_display"`
	SendTime        time.Time `gorm:"column:send_time"`
	Plug            bool      `gorm:"column:plug"`
	Door1           bool      `gorm:"column:door1"`
	Door2           bool      `gorm:"column:door2"`
	Door3           bool      `gorm:"column:door3"`
	Internet        bool      `gorm:"column:internet"`
	Probe           string    `gorm:"column:probe"`
	Battery         int       `gorm:"column:battery"`
	TempInternal    *float64  `gorm:"column:temp_internal"`
	ExtMemory       bool      `gorm:"column:ext_memory"`
	DeviceId        *string   `gorm:"column:device_id"`
	ProbeId         *string   `gorm:"column:probe_id"`
	CreateAt        time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt        time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (LogDayArchiveRow) TableName() string { return "log_day_archive" }

type DeviceAuditRow struct {
	Id         string          `gorm:"column:id;primaryKey"`
	DeviceId   string          `gorm:"column:device_id"`
	StaticName string          `gorm:"column:static_name"`
	Action     string          `gorm:"column:action"`
	ActorId    *string         `gorm:"column:actor_id"`
	ActorName  *string         `gorm:"column:actor_name"`
	ActorRole  *string         `gorm:"column:actor_role"`
	Snapshot   json.RawMessage `gorm:"column:snapshot;type:jsonb"`
	CreateAt   time.Time       `gorm:"column:create_at;autoCreateTime"`
}

func (DeviceAuditRow) TableName() string { return "device_audit" }

type UserAuditRow struct {
	Id         string          `gorm:"column:id;primaryKey"`
	EntityType string          `gorm:"column:entity_type"`
	EntityId   string          `gorm:"column:entity_id"`
	Action     string          `gorm:"column:action"`
	ActorId    *string         `gorm:"column:actor_id"`
	ActorName  *string         `gorm:"column:actor_name"`
	ActorRole  *string         `gorm:"column:actor_role"`
	Snapshot   json.RawMessage `gorm:"column:snapshot;type:jsonb"`
	CreateAt   time.Time       `gorm:"column:create_at;autoCreateTime"`
}

func (UserAuditRow) TableName() string { return "user_audit" }

type FirmwaresRow struct {
	Id          string    `gorm:"column:id;primaryKey"`
	Version     string    `gorm:"column:version"`
	Name        string    `gorm:"column:name"`
	Description *string   `gorm:"column:description"`
	FileKey     string    `gorm:"column:file_key"`
	FileName    string    `gorm:"column:file_name"`
	FileSize    int       `gorm:"column:file_size"`
	Checksum    *string   `gorm:"column:checksum"`
	CreateAt    time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt    time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (FirmwaresRow) TableName() string { return "firmwares" }

type ArchiveExportRow struct {
	SourceTable string    `gorm:"column:source_table;primaryKey"`
	Month       time.Time `gorm:"column:month;primaryKey;type:date"`
	RowCount    int64     `gorm:"column:row_count"`
	ObjectKey   string    `gorm:"column:object_key"`
	Sha256      string    `gorm:"column:sha256"`
	ExportedAt  time.Time `gorm:"column:exported_at"`
}

func (ArchiveExportRow) TableName() string { return "archive_export" }

type ArchiveRestoreRow struct {
	Month      time.Time `gorm:"column:month;primaryKey;type:date"`
	RowCount   int64     `gorm:"column:row_count"`
	ObjectKey  string    `gorm:"column:object_key"`
	RestoredAt time.Time `gorm:"column:restored_at"`
}

func (ArchiveRestoreRow) TableName() string { return "archive_restore" }

type RestoredWindowRow struct {
	Id          string     `gorm:"column:id;primaryKey"`
	SourceTable string     `gorm:"column:source_table"`
	DeviceId    string     `gorm:"column:device_id"`
	Month       time.Time  `gorm:"column:month;type:date"`
	Status      string     `gorm:"column:status"`
	RowCount    int64      `gorm:"column:row_count"`
	Error       *string    `gorm:"column:error"`
	RequestedAt time.Time  `gorm:"column:requested_at"`
	RestoredAt  *time.Time `gorm:"column:restored_at"`
	LastReadAt  time.Time  `gorm:"column:last_read_at"`
	ExpiresAt   time.Time  `gorm:"column:expires_at"`
}

func (RestoredWindowRow) TableName() string { return "restored_window" }

type ArchiveJobRunRow struct {
	Id          string     `gorm:"column:id;primaryKey"`
	Job         string     `gorm:"column:job"`
	SourceTable *string    `gorm:"column:source_table"`
	Month       *time.Time `gorm:"column:month;type:date"`
	Status      string     `gorm:"column:status"`
	RowCount    *int64     `gorm:"column:row_count"`
	Sha256      *string    `gorm:"column:sha256"`
	Error       *string    `gorm:"column:error"`
	StartedAt   time.Time  `gorm:"column:started_at"`
	FinishedAt  *time.Time `gorm:"column:finished_at"`
}

func (ArchiveJobRunRow) TableName() string { return "archive_job_run" }

type LegacySyncMapRow struct {
	Entity          string    `gorm:"column:entity;primaryKey"`
	LegacyId        string    `gorm:"column:legacy_id;primaryKey"`
	TargetId        string    `gorm:"column:target_id"`
	LegacyUpdatedAt time.Time `gorm:"column:legacy_updated_at"`
	Retired         bool      `gorm:"column:retired"`
	CreateAt        time.Time `gorm:"column:create_at;autoCreateTime"`
	UpdateAt        time.Time `gorm:"column:update_at;autoUpdateTime"`
}

func (LegacySyncMapRow) TableName() string { return "legacy_sync_map" }

type DeviceEventsRow struct {
	Id         string          `gorm:"column:id;primaryKey"`
	Serial     string          `gorm:"column:serial"`
	OccurredAt time.Time       `gorm:"column:occurred_at"`
	Severity   string          `gorm:"column:severity"`
	Code       string          `gorm:"column:code"`
	Message    *string         `gorm:"column:message"`
	Context    json.RawMessage `gorm:"column:context;type:jsonb"`
	Firmware   *string         `gorm:"column:firmware"`
	Count      int             `gorm:"column:count"`
	CreateAt   time.Time       `gorm:"column:create_at;autoCreateTime"`
}

func (DeviceEventsRow) TableName() string { return "device_events" }

type DeviceHealthRow struct {
	Serial     string    `gorm:"column:serial;primaryKey"`
	ReportedAt time.Time `gorm:"column:reported_at;primaryKey"`
	Rssi       *int      `gorm:"column:rssi"`
	FreeHeap   *int      `gorm:"column:free_heap"`
	Uptime     *int      `gorm:"column:uptime"`
	Battery    *int      `gorm:"column:battery"`
	Firmware   *string   `gorm:"column:firmware"`
	CreateAt   time.Time `gorm:"column:create_at;autoCreateTime"`
}

func (DeviceHealthRow) TableName() string { return "device_health" }

// Prisma generated ids in the application, so the database has no default.
func newID(id *string) {
	if *id == "" {
		*id = uuid.NewString()
	}
}

func (r *DevicesRow) BeforeCreate(*gorm.DB) error           { newID(&r.Id); return nil }
func (r *HardwareRow) BeforeCreate(*gorm.DB) error          { newID(&r.Id); return nil }
func (r *DeviceAssignmentsRow) BeforeCreate(*gorm.DB) error { newID(&r.Id); return nil }
func (r *ProbesRow) BeforeCreate(*gorm.DB) error            { newID(&r.Id); return nil }
func (r *ConfigsRow) BeforeCreate(*gorm.DB) error           { newID(&r.Id); return nil }
func (r *RepairsRow) BeforeCreate(*gorm.DB) error           { newID(&r.Id); return nil }
func (r *WarrantiesRow) BeforeCreate(*gorm.DB) error        { newID(&r.Id); return nil }
func (r *LogDaysRow) BeforeCreate(*gorm.DB) error           { newID(&r.Id); return nil }
func (r *NotificationsRow) BeforeCreate(*gorm.DB) error     { newID(&r.Id); return nil }
func (r *LogDayArchiveRow) BeforeCreate(*gorm.DB) error     { newID(&r.Id); return nil }
func (r *DeviceAuditRow) BeforeCreate(*gorm.DB) error       { newID(&r.Id); return nil }
func (r *UserAuditRow) BeforeCreate(*gorm.DB) error         { newID(&r.Id); return nil }
func (r *FirmwaresRow) BeforeCreate(*gorm.DB) error         { newID(&r.Id); return nil }
func (r *RestoredWindowRow) BeforeCreate(*gorm.DB) error    { newID(&r.Id); return nil }
func (r *ArchiveJobRunRow) BeforeCreate(*gorm.DB) error     { newID(&r.Id); return nil }
func (r *DeviceEventsRow) BeforeCreate(*gorm.DB) error      { newID(&r.Id); return nil }

// Models lists every table.
func Models() []any {
	return []any{&DevicesRow{}, &HardwareRow{}, &DeviceAssignmentsRow{}, &ProbesRow{}, &ConfigsRow{}, &RepairsRow{}, &WarrantiesRow{}, &LogDaysRow{}, &NotificationsRow{}, &LogDayArchiveRow{}, &DeviceAuditRow{}, &UserAuditRow{}, &FirmwaresRow{}, &ArchiveExportRow{}, &ArchiveRestoreRow{}, &RestoredWindowRow{}, &ArchiveJobRunRow{}, &LegacySyncMapRow{}, &DeviceEventsRow{}, &DeviceHealthRow{}}
}
