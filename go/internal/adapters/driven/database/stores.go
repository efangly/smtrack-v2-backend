package database

import (
	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Each row and its entity have the same fields, so they convert directly.

func NewDevices(db *gorm.DB) ports.Store[domain.Device] {
	return newStore(db, func(r DevicesRow) domain.Device { return domain.Device(r) },
		func(e domain.Device) DevicesRow { return DevicesRow(e) })
}

func NewHardware(db *gorm.DB) ports.Store[domain.Hardware] {
	return newStore(db, func(r HardwareRow) domain.Hardware { return domain.Hardware(r) },
		func(e domain.Hardware) HardwareRow { return HardwareRow(e) })
}

func NewAssignments(db *gorm.DB) ports.Store[domain.DeviceAssignment] {
	return newStore(db, func(r DeviceAssignmentsRow) domain.DeviceAssignment { return domain.DeviceAssignment(r) },
		func(e domain.DeviceAssignment) DeviceAssignmentsRow { return DeviceAssignmentsRow(e) })
}

func NewProbes(db *gorm.DB) ports.Store[domain.Probe] {
	return newStore(db, func(r ProbesRow) domain.Probe { return domain.Probe(r) },
		func(e domain.Probe) ProbesRow { return ProbesRow(e) })
}

func NewConfigs(db *gorm.DB) ports.Store[domain.Config] {
	return newStore(db, func(r ConfigsRow) domain.Config { return domain.Config(r) },
		func(e domain.Config) ConfigsRow { return ConfigsRow(e) })
}

func NewRepairs(db *gorm.DB) ports.Store[domain.Repair] {
	return newStore(db, func(r RepairsRow) domain.Repair { return domain.Repair(r) },
		func(e domain.Repair) RepairsRow { return RepairsRow(e) })
}

func NewWarranties(db *gorm.DB) ports.Store[domain.Warranty] {
	return newStore(db, func(r WarrantiesRow) domain.Warranty { return domain.Warranty(r) },
		func(e domain.Warranty) WarrantiesRow { return WarrantiesRow(e) })
}

func NewFirmwares(db *gorm.DB) ports.Store[domain.Firmware] {
	return newStore(db, func(r FirmwaresRow) domain.Firmware { return domain.Firmware(r) },
		func(e domain.Firmware) FirmwaresRow { return FirmwaresRow(e) })
}

func NewDeviceAudit(db *gorm.DB) ports.Store[domain.DeviceAudit] {
	return newStore(db, func(r DeviceAuditRow) domain.DeviceAudit { return domain.DeviceAudit(r) },
		func(e domain.DeviceAudit) DeviceAuditRow { return DeviceAuditRow(e) })
}

func NewUserAudit(db *gorm.DB) ports.Store[domain.UserAudit] {
	return newStore(db, func(r UserAuditRow) domain.UserAudit { return domain.UserAudit(r) },
		func(e domain.UserAudit) UserAuditRow { return UserAuditRow(e) })
}

func NewLogs(db *gorm.DB) ports.Store[domain.LogDay] {
	return newStore(db, func(r LogDaysRow) domain.LogDay { return domain.LogDay(r) },
		func(e domain.LogDay) LogDaysRow { return LogDaysRow(e) })
}

func NewNotifications(db *gorm.DB) ports.Store[domain.Notification] {
	return newStore(db, func(r NotificationsRow) domain.Notification { return domain.Notification(r) },
		func(e domain.Notification) NotificationsRow { return NotificationsRow(e) })
}

func NewDeviceEvents(db *gorm.DB) ports.Store[domain.DeviceEvent] {
	return newStore(db, func(r DeviceEventsRow) domain.DeviceEvent { return domain.DeviceEvent(r) },
		func(e domain.DeviceEvent) DeviceEventsRow { return DeviceEventsRow(e) })
}

func NewDeviceHealth(db *gorm.DB) ports.Store[domain.DeviceHealth] {
	return newStore(db, func(r DeviceHealthRow) domain.DeviceHealth { return domain.DeviceHealth(r) },
		func(e domain.DeviceHealth) DeviceHealthRow { return DeviceHealthRow(e) })
}

func NewLogArchive(db *gorm.DB) ports.Store[domain.LogDay] {
	return newStore(db, func(r LogDayArchiveRow) domain.LogDay { return domain.LogDay(r) },
		func(e domain.LogDay) LogDayArchiveRow { return LogDayArchiveRow(e) })
}

func NewArchiveExports(db *gorm.DB) ports.Store[domain.ArchiveExport] {
	return newStore(db, func(r ArchiveExportRow) domain.ArchiveExport { return domain.ArchiveExport(r) },
		func(e domain.ArchiveExport) ArchiveExportRow { return ArchiveExportRow(e) })
}

func NewArchiveRestores(db *gorm.DB) ports.Store[domain.ArchiveRestore] {
	return newStore(db, func(r ArchiveRestoreRow) domain.ArchiveRestore { return domain.ArchiveRestore(r) },
		func(e domain.ArchiveRestore) ArchiveRestoreRow { return ArchiveRestoreRow(e) })
}

func NewRestoredWindows(db *gorm.DB) ports.Store[domain.RestoredWindow] {
	return newStore(db, func(r RestoredWindowRow) domain.RestoredWindow { return domain.RestoredWindow(r) },
		func(e domain.RestoredWindow) RestoredWindowRow { return RestoredWindowRow(e) })
}

func NewArchiveRuns(db *gorm.DB) ports.Store[domain.ArchiveJobRun] {
	return newStore(db, func(r ArchiveJobRunRow) domain.ArchiveJobRun { return domain.ArchiveJobRun(r) },
		func(e domain.ArchiveJobRun) ArchiveJobRunRow { return ArchiveJobRunRow(e) })
}
