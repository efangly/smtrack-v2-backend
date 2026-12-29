package domain

import (
	"encoding/json"
	"time"
)

// Field names are the API's names with the first letter raised: the wire
// encoder relies on it. No tags here.

type Device struct {
	Id           string
	Serial       *string
	StaticName   string
	TenantId     *string
	DepartmentId string
	Name         *string
	Status       bool
	Seq          int
	Location     *string
	Position     *string
	PositionPic  *string
	Remark       *string
	Online       bool
	Tag          *string
	CreateAt     time.Time
	UpdateAt     time.Time
}

type Hardware struct {
	Id          string
	Serial      string
	Firmware    string
	Token       *string
	InstallDate *time.Time
	CreateAt    time.Time
	UpdateAt    time.Time
}

type DeviceAssignment struct {
	Id        string
	DeviceId  string
	Serial    string
	StartedAt time.Time
	EndedAt   *time.Time
	Reason    *string
	CreateAt  time.Time
	UpdateAt  time.Time
}

type Probe struct {
	Id                    string
	DeviceId              string
	Name                  *string
	Type                  *string
	Channel               string
	TempMin               float64
	TempMax               float64
	HumiMin               float64
	HumiMax               float64
	TempAdj               float64
	HumiAdj               float64
	StampTime             *string
	DoorQty               int
	Position              *string
	MuteAlarmDuration     *string
	DoorSound             bool
	DoorAlarmTime         *string
	MuteDoorAlarmDuration *string
	NotiDelay             int
	NotiToNormal          bool
	NotiMobile            bool
	NotiRepeat            int
	FirstDay              string
	SecondDay             string
	ThirdDay              string
	FirstTime             *string
	SecondTime            *string
	ThirdTime             *string
	CreateAt              time.Time
	UpdateAt              time.Time
}

type Config struct {
	Id         string
	DeviceId   string
	Dhcp       bool
	Ip         *string
	Mac        *string
	Subnet     *string
	Gateway    *string
	Dns        *string
	DhcpEth    *bool
	IpEth      *string
	MacEth     *string
	SubnetEth  *string
	GatewayEth *string
	DnsEth     *string
	Ssid       *string
	Password   *string
	SimSP      *string
	Email1     *string
	Email2     *string
	Email3     *string
	HardReset  *string
	CreateAt   time.Time
	UpdateAt   time.Time
}

type Repair struct {
	Id             string
	Seq            int
	Serial         string
	DevName        *string
	Info           *string
	Info1          *string
	Info2          *string
	Address        *string
	Ward           *string
	Detail         *string
	Phone          *string
	Status         *string
	WarrantyStatus *string
	Remark         *string
	CreateAt       time.Time
	UpdateAt       time.Time
}

type Warranty struct {
	Id              string
	Serial          string
	DevName         *string
	Product         *string
	Model           *string
	InstallDate     *string
	CustomerName    *string
	CustomerAddress *string
	SaleDepartment  *string
	Invoice         *string
	Expire          time.Time
	Status          bool
	Note            *string
	CreateAt        time.Time
	UpdateAt        time.Time
}

type LogDay struct {
	Id              string
	Serial          string
	Temp            float64
	TempDisplay     float64
	Humidity        float64
	HumidityDisplay float64
	SendTime        time.Time
	Plug            bool
	Door1           bool
	Door2           bool
	Door3           bool
	Internet        bool
	Probe           string
	Battery         int
	TempInternal    *float64
	ExtMemory       bool
	DeviceId        *string
	ProbeId         *string
	CreateAt        time.Time
	UpdateAt        time.Time
}

type DeviceAudit struct {
	Id         string
	DeviceId   string
	StaticName string
	Action     string
	ActorId    *string
	ActorName  *string
	ActorRole  *string
	Snapshot   json.RawMessage
	CreateAt   time.Time
}

type UserAudit struct {
	Id         string
	EntityType string
	EntityId   string
	Action     string
	ActorId    *string
	ActorName  *string
	ActorRole  *string
	Snapshot   json.RawMessage
	CreateAt   time.Time
}

type Firmware struct {
	Id          string
	Version     string
	Name        string
	Description *string
	FileKey     string
	FileName    string
	FileSize    int
	Checksum    *string
	CreateAt    time.Time
	UpdateAt    time.Time
}

type Notification struct {
	Id           string
	Serial       string
	Message      string
	Detail       string
	Status       bool
	DeliveredSse bool
	DeliveredFcm bool
	IsRead       bool
	ReadAt       *time.Time
	Category     string
	Severity     string
	DeviceId     *string
	ProbeId      *string
	Probe        *string
	SourceId     *string
	CreateAt     time.Time
	UpdateAt     time.Time
}

type DeviceEvent struct {
	Id         string
	Serial     string
	OccurredAt time.Time
	Severity   string
	Code       string
	Message    *string
	Context    json.RawMessage
	Firmware   *string
	Count      int
	CreateAt   time.Time
}

type DeviceHealth struct {
	Serial     string
	ReportedAt time.Time
	Rssi       *int
	FreeHeap   *int
	Uptime     *int
	Battery    *int
	Firmware   *string
	CreateAt   time.Time
}
