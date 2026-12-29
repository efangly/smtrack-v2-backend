package input

func optional(t Type, names ...string) Schema {
	out := make(Schema, len(names))
	for i, n := range names {
		out[i] = Field{Name: n, Type: t}
	}
	return out
}

func required(name string) Field {
	return Field{Name: name, Type: String, Required: true, NotEmpty: true}
}

func join(parts ...Schema) Schema {
	var out Schema
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

var days = []string{"OFF", "ALL", "MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN"}

var (
	CreateDevice = join(
		Schema{required("serial"), required("tenantId"), required("departmentId"), required("staticName")},
		optional(String, "name"),
		Schema{{Name: "status", Type: FormBool, Required: true}, {Name: "seq", Type: FormInt, Required: true}, required("firmware")},
		optional(String, "remark", "position", "location", "tag"),
		optional(Date, "installDate"),
	)
	UpdateDevice = Partial(CreateDevice)
	SwapDevice   = Schema{
		{Name: "serial", Type: String, Required: true, NotEmpty: true, MaxLen: 150},
		{Name: "reason", Type: String, MaxLen: 255},
	}

	CreateProbe = join(
		optional(String, "name", "type", "channel"),
		optional(Number, "tempMin", "tempMax", "humiMin", "humiMax", "tempAdj", "humiAdj"),
		optional(String, "stampTime"),
		optional(Int, "doorQty"),
		optional(String, "position", "muteAlarmDuration"),
		optional(Bool, "doorSound"),
		optional(String, "doorAlarmTime", "muteDoorAlarmDuration"),
		optional(Int, "notiDelay"),
		optional(Bool, "notiToNormal", "notiMobile"),
		optional(Int, "notiRepeat"),
		Schema{{Name: "firstDay", Enum: days}, {Name: "secondDay", Enum: days}, {Name: "thirdDay", Enum: days}},
		optional(String, "firstTime", "secondTime", "thirdTime"),
	)
	UpdateProbe = Partial(CreateProbe)

	CreateConfig = join(
		optional(Bool, "dhcp"),
		optional(String, "ip", "mac", "subnet", "gateway", "dns"),
		optional(Bool, "dhcpEth"),
		optional(String, "ipEth", "macEth", "subnetEth", "gatewayEth", "dnsEth",
			"ssid", "password", "simSP", "email1", "email2", "email3", "hardReset"),
	)
	UpdateConfig = Partial(CreateConfig)

	RepairStatuses = []string{"pending", "in_progress", "resolved"}
	CreateRepair   = join(
		Schema{required("serial")},
		optional(String, "devName", "info", "info1", "info2", "address", "ward", "detail", "phone"),
		Schema{{Name: "status", Enum: RepairStatuses}},
		optional(String, "warrantyStatus", "remark"),
	)
	UpdateRepair = Partial(CreateRepair)

	CreateWarranty = join(
		Schema{required("serial")},
		optional(String, "devName", "product", "model", "installDate", "customerName", "customerAddress", "saleDepartment", "invoice"),
		optional(ISODate, "expire"),
		optional(Bool, "status"),
		optional(String, "note"),
	)
	UpdateWarranty = Partial(CreateWarranty)

	CreateFirmware = join(Schema{required("version"), required("name")}, optional(String, "description"))
	UpdateFirmware = Partial(CreateFirmware)

	AdjustDevice = optional(String, "name", "remark", "position")
)
