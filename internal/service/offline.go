package service

import (
	"time"

	"edgetelemetry/internal/model"
	"edgetelemetry/internal/store"
)

// OfflineSweep periodically detects devices that have not reported within the
// offline window and transitions them to offline, emitting an event.
type OfflineSweep struct {
	store        *store.Store
	offlineAfter time.Duration
	route        func(*model.Event) error
}

// NewOfflineSweep builds the background sweeper. The route callback is invoked
// for each generated offline event so it is dispatched to the event stream and
// a route log is recorded, mirroring the ingest path.
func NewOfflineSweep(st *store.Store, offlineAfter time.Duration, route func(*model.Event) error) *OfflineSweep {
	return &OfflineSweep{store: st, offlineAfter: offlineAfter, route: route}
}

// RunOnce scans stale devices and marks them offline with a generated event.
func (o *OfflineSweep) RunOnce() error {
	if o.offlineAfter <= 0 {
		return nil
	}
	cutoff := store.NowMS() - o.offlineAfter.Milliseconds()
	stale, err := o.store.ListStaleDevices(cutoff)
	if err != nil {
		return err
	}
	for _, d := range stale {
		// Transition the device to offline before any alert is produced. Only
		// when the state change is persisted do we build and deliver the offline
		// event, so a failed update leaves no orphaned event or route log and a
		// retry starts from a clean state. This mirrors the ingest path, which
		// persists the state migration before emitting its events.
		if err := o.store.UpdateDeviceState(d.DeviceID, model.DeviceStateOffline, d.LastSeenAtMS); err != nil {
			return err
		}
		ev := model.Event{
			DeviceID:     d.DeviceID,
			RuleName:     "offline_detected",
			RuleType:     model.RuleTypeMigration,
			Severity:     model.SeverityWarning,
			HitValue:     d.State + "->" + model.DeviceStateOffline,
			OccurredAtMS: store.NowMS(),
			Status:       model.EventStateCreated,
		}
		if o.route != nil {
			// The route callback persists the event and dispatches it; routing
			// failures are recorded on the event itself so they remain auditable.
			if err := o.route(&ev); err != nil {
				return err
			}
		}
	}
	return nil
}

// Start runs the sweeper in a goroutine until the done channel closes.
func (o *OfflineSweep) Start(done <-chan struct{}, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				_ = o.RunOnce()
			}
		}
	}()
}
