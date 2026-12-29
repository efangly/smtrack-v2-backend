package services

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Reports are the graph, the daily summary and what the phone app reads.
type Reports struct {
	Devices  ports.Store[domain.Device]
	Probes   ports.Store[domain.Probe]
	Logs     ports.Store[domain.LogDay]
	Archived ports.Store[domain.LogDay]
	Rows     ports.Reports
	Assign   *Assignments
	Restored *Restored
	Notices  *Notifications
	Cache    ports.Cache
}

type GraphQuery struct {
	// Range is 1d, 7d, 30d or custom; empty is 1d.
	Range    string
	From, To *time.Time
	ProbeID  string
}

// window turns a named range into its bounds.
func window(name string, from, to *time.Time) (time.Time, time.Time, error) {
	if name == "custom" {
		if from == nil || to == nil {
			return time.Time{}, time.Time{}, domain.NewError(domain.KindInvalid, "from and to are required when range=custom")
		}
		return *from, *to, nil
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	return now.Add(-time.Duration(rangeDays[name]) * 24 * time.Hour), now, nil
}

func dayAgo() time.Time { return time.Now().UTC().Add(-24 * time.Hour) }

// Series is one line per probe with raw points, oldest first.
func (s *Reports) Series(ctx context.Context, deviceID string, q GraphQuery) ([]domain.ProbeSeries, error) {
	if q.Range == "" {
		q.Range = "1d"
	}
	from, to, err := window(q.Range, q.From, q.To)
	if err != nil {
		return nil, err
	}
	// Outside the cache, so reading keeps restored data alive.
	if err := s.Restored.EnsureRange(ctx, deviceID, from, to); err != nil {
		return nil, err
	}
	probeKey := q.ProbeID
	if probeKey == "" {
		probeKey = "all"
	}
	key := fmt.Sprintf("graph:%s:%s:%d:%d:%s", deviceID, q.Range, from.UnixMilli(), to.UnixMilli(), probeKey)
	var series []domain.ProbeSeries
	if s.Cache.Get(ctx, key, &series) {
		return series, nil
	}

	probeWhere := []domain.Cond{domain.Is("DeviceId", deviceID)}
	logWhere := []domain.Cond{domain.Is("DeviceId", deviceID), domain.AtLeast("SendTime", from), domain.AtMost("SendTime", to)}
	if q.ProbeID != "" {
		probeWhere = append(probeWhere, byID(q.ProbeID))
		logWhere = append(logWhere, domain.Is("ProbeId", q.ProbeID))
	}
	probes, err := s.Probes.Find(ctx, domain.Query{Where: probeWhere, OrderBy: "Channel"})
	if err != nil {
		return nil, err
	}
	sorted := domain.Query{Where: logWhere, OrderBy: "SendTime"}
	logs, err := s.Logs.Find(ctx, sorted)
	if err != nil {
		return nil, err
	}
	if from.Before(domain.HotWindowStart(time.Now())) {
		older, err := s.Archived.Find(ctx, sorted)
		if err != nil {
			return nil, err
		}
		logs = append(older, logs...)
		slices.SortStableFunc(logs, func(a, b domain.LogDay) int { return a.SendTime.Compare(b.SendTime) })
	}
	series = group(probes, logs, q.ProbeID)
	s.Cache.Set(ctx, key, series, 30)
	return series, nil
}

func group(probes []domain.Probe, logs []domain.LogDay, probeID string) []domain.ProbeSeries {
	series := make([]domain.ProbeSeries, 0, len(probes)+1)
	index := map[string]int{}
	for _, p := range probes {
		index[p.Id] = len(series)
		series = append(series, domain.ProbeSeries{ProbeId: &p.Id, Channel: p.Channel, Name: p.Name,
			TempMin: p.TempMin, TempMax: p.TempMax, HumiMin: p.HumiMin, HumiMax: p.HumiMax, Points: []domain.LogDay{}})
	}
	var unassigned []domain.LogDay
	for _, log := range logs {
		if i, ok := index[deref(log.ProbeId)]; ok {
			series[i].Points = append(series[i].Points, log)
		} else {
			unassigned = append(unassigned, log)
		}
	}
	// Data without a probe must still be seen, unless one line was asked for.
	if probeID == "" && len(unassigned) > 0 {
		series = append(series, domain.ProbeSeries{Channel: "unassigned", Points: unassigned})
	}
	return series
}

const summaryDays = 7

// Summary is each probe's daily minimum, maximum and average.
func (s *Reports) Summary(ctx context.Context, deviceID string) ([]domain.DailyRollup, error) {
	key := "logday:" + deviceID + ":" + strconv.Itoa(summaryDays)
	var found []domain.DailyRollup
	if s.Cache.Get(ctx, key, &found) {
		return found, nil
	}
	found, err := s.Rows.DailyRollup(ctx, deviceID, summaryDays)
	if err != nil {
		return nil, err
	}
	found = list(found)
	s.Cache.Set(ctx, key, found, 60)
	return found, nil
}

// MobileNotifications are the last day's, newest first.
func (s *Reports) MobileNotifications(ctx context.Context, deviceID string, p domain.PageRequest, scope domain.Scope) (domain.Page[domain.NotificationItem], error) {
	var none domain.Page[domain.NotificationItem]
	device := deviceID
	if device == "" {
		device = "all"
	}
	key := fmt.Sprintf("mobile:notification:%s:%s:%d:%d", scope.Key(), device, p.Page, p.Limit)
	var cached struct {
		Data  []domain.NotificationItem
		Total int
	}
	if !s.Cache.Get(ctx, key, &cached) {
		where, _ := visible(scope)
		where = append(where, domain.AtLeast("CreateAt", dayAgo()))
		// Both conditions hold: a device out of scope gives an empty list.
		if deviceID != "" {
			where = append(where, domain.Is("DeviceId", deviceID))
		}
		page, err := paginate(ctx, s.Notices.Rows, domain.Query{Where: where, OrderBy: "CreateAt", Desc: true}, p)
		if err != nil {
			return none, err
		}
		items, err := s.Notices.withNames(ctx, page.Data)
		if err != nil {
			return none, err
		}
		cached.Data, cached.Total = items, page.Total
		s.Cache.Set(ctx, key, cached, 15)
	}
	return domain.NewPage(cached.Data, cached.Total, p), nil
}

// Department is every position of one department with its latest readings.
func (s *Reports) Department(ctx context.Context, departmentID string, scope domain.Scope) ([]domain.MobileDevice, error) {
	key := "mobile:dept:" + departmentID + ":" + scope.Key()
	var out []domain.MobileDevice
	if s.Cache.Get(ctx, key, &out) {
		return out, nil
	}
	// The scope is its own condition, so asking for another department finds
	// nothing instead of widening it.
	where := []domain.Cond{domain.Is("DepartmentId", departmentID)}
	if !scope.Global {
		where = append(where, domain.Is("TenantId", scope.TenantID))
		if !scope.AllDepartments {
			where = append(where, domain.OneOf("DepartmentId", list(scope.Departments)))
		}
	}
	devices, err := s.Devices.Find(ctx, domain.Query{Where: where, OrderBy: "Seq"})
	if err != nil {
		return nil, err
	}
	out = make([]domain.MobileDevice, len(devices))
	if len(devices) > 0 {
		ids := make([]string, len(devices))
		for i, d := range devices {
			ids[i] = d.Id
		}
		probes, err := s.Probes.Find(ctx, domain.Query{Where: []domain.Cond{domain.OneOf("DeviceId", ids)}, OrderBy: "Channel"})
		if err != nil {
			return nil, err
		}
		probeIDs := make([]string, len(probes))
		for i, p := range probes {
			probeIDs[i] = p.Id
		}
		since := dayAgo()
		latest, err := s.Rows.LatestPerProbe(ctx, probeIDs, since)
		if err != nil {
			return nil, err
		}
		counts, err := s.Rows.NotificationCounts(ctx, ids, since)
		if err != nil {
			return nil, err
		}
		position := map[string]int{}
		for i, d := range devices {
			position[d.Id] = i
			out[i] = domain.MobileDevice{Device: d, Probe: []domain.MobileProbe{}, NotificationCount: counts[d.Id]}
		}
		for _, p := range probes {
			i := position[p.DeviceId]
			entry := domain.MobileProbe{Probe: p, Log: []domain.LogDay{}}
			if log, ok := latest[p.Id]; ok {
				entry.Log = append(entry.Log, log)
			}
			out[i].Probe = append(out[i].Probe, entry)
		}
	}
	s.Cache.Set(ctx, key, out, 15)
	return out, nil
}

// MobileGraph is the last day, thinned for a phone screen.
func (s *Reports) MobileGraph(ctx context.Context, serialOrName string, scope domain.Scope) ([]domain.MobileSeries, error) {
	deviceID, err := s.Assign.ResolveOrNotFound(ctx, serialOrName, scope)
	if err != nil {
		return nil, err
	}
	series, err := s.Series(ctx, deviceID, GraphQuery{Range: "1d"})
	if err != nil {
		return nil, err
	}
	out := make([]domain.MobileSeries, len(series))
	for i, line := range series {
		points := []domain.MobilePoint{}
		for _, log := range downsample(line.Points, maxMobilePoints) {
			points = append(points, domain.MobilePoint{SendTime: log.SendTime, TempDisplay: log.TempDisplay, HumidityDisplay: log.HumidityDisplay})
		}
		out[i] = domain.MobileSeries{ProbeId: line.ProbeId, Channel: line.Channel, Name: line.Name,
			TempMin: line.TempMin, TempMax: line.TempMax, HumiMin: line.HumiMin, HumiMax: line.HumiMax, Points: points}
	}
	return out, nil
}

const maxMobilePoints = 300

// downsample keeps each stretch's extremes, so spikes survive, plus both ends.
func downsample(points []domain.LogDay, limit int) []domain.LogDay {
	if len(points) <= limit {
		return points
	}
	// At most 4 points a stretch: min and max of two values.
	buckets := (limit - 2) / 4
	size := (len(points) + buckets - 1) / buckets
	keep := map[int]bool{0: true, len(points) - 1: true}
	for from := 0; from < len(points); from += size {
		to := min(from+size, len(points))
		for _, value := range []func(domain.LogDay) float64{
			func(l domain.LogDay) float64 { return l.TempDisplay },
			func(l domain.LogDay) float64 { return l.HumidityDisplay },
		} {
			low, high := from, from
			for i := from + 1; i < to; i++ {
				if value(points[i]) < value(points[low]) {
					low = i
				}
				if value(points[i]) > value(points[high]) {
					high = i
				}
			}
			keep[low], keep[high] = true, true
		}
	}
	out := make([]domain.LogDay, 0, len(keep))
	for i, p := range points {
		if keep[i] {
			out = append(out, p)
		}
	}
	return out
}
