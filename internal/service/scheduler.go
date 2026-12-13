package service

import (
	"context"
	"log"
	"sync"
	"time"

	"subhub/internal/store"
)

// Start launches the background scheduler: due upstream refreshes and periodic
// log pruning. It returns immediately and stops when ctx is cancelled.
func (s *Service) Start(ctx context.Context) {
	go func() {
		s.cleanup()
		cleanupTimer := time.NewTicker(6 * time.Hour)
		defer cleanupTimer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-cleanupTimer.C:
				s.cleanup()
			}
		}
	}()

	go func() {
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		s.refreshDue(ctx)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.refreshDue(ctx)
			}
		}
	}()
}

func (s *Service) cleanup() {
	s.store.DeleteExpiredSessions()
	if err := s.store.PruneLogs(time.Now().AddDate(0, 0, -90)); err != nil {
		log.Printf("prune logs: %v", err)
	}
}

// RefreshAll refreshes every enabled URL-backed upstream, bounded to three
// concurrent fetches. It returns a map of upstream ID to error.
func (s *Service) RefreshAll(ctx context.Context) map[int64]string {
	ups, err := s.store.ListUpstreams()
	if err != nil {
		return map[int64]string{-1: err.Error()}
	}
	errs := map[int64]string{}
	var mu sync.Mutex
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, u := range ups {
		if !u.Enabled || u.Source == "content" {
			continue
		}
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if _, err := s.RefreshUpstream(ctx, id); err != nil {
				mu.Lock()
				errs[id] = err.Error()
				mu.Unlock()
			}
		}(u.ID)
	}
	wg.Wait()
	return errs
}

// RefreshUpstreamsForProfile pulls every enabled URL/API upstream the profile
// uses straight from its source, so a client-triggered subscription update
// reflects the provider's current node list instead of the last cached copy.
// Fetches run concurrently. A failing upstream does not fail the build: its
// error is returned for the caller to surface as a warning while the previous
// cache keeps serving. nil means everything came back fine.
func (s *Service) RefreshUpstreamsForProfile(ctx context.Context, p *store.Profile) map[int64]string {
	ups, err := s.store.ListUpstreams()
	if err != nil {
		return map[int64]string{-1: err.Error()}
	}
	if len(p.UpstreamIDs) > 0 {
		wanted := make(map[int64]bool, len(p.UpstreamIDs))
		for _, id := range p.UpstreamIDs {
			wanted[id] = true
		}
		filtered := ups[:0]
		for _, u := range ups {
			if wanted[u.ID] {
				filtered = append(filtered, u)
			}
		}
		ups = filtered
	}
	errs := map[int64]string{}
	var mu sync.Mutex
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for _, u := range ups {
		if !u.Enabled || u.Source == "content" {
			continue
		}
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				errs[id] = "刷新超时，使用缓存"
				mu.Unlock()
				return
			}
			// RefreshUpstream waits on the per-upstream lock, so concurrent
			// subscription requests or the auto-refresh job never double-fetch;
			// whoever gets there second reuses the fresh result.
			if _, err := s.RefreshUpstream(ctx, id); err != nil {
				mu.Lock()
				errs[id] = err.Error()
				mu.Unlock()
			}
		}(u.ID)
	}
	wg.Wait()
	return errs
}

func (s *Service) refreshDue(ctx context.Context) {
	if s.store.GetSetting("auto_refresh", "1") != "1" {
		return
	}
	ups, err := s.store.ListUpstreams()
	if err != nil {
		log.Printf("list upstreams: %v", err)
		return
	}
	now := time.Now()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)
	for _, u := range ups {
		if !u.Enabled || u.Source == "content" || u.RefreshInterval <= 0 {
			continue
		}
		due := u.LastFetchedAt == nil || now.Sub(*u.LastFetchedAt) >= time.Duration(u.RefreshInterval)*time.Second
		if !due {
			continue
		}
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if _, err := s.RefreshUpstream(ctx, id); err != nil {
				log.Printf("auto refresh upstream %d: %v", id, err)
			}
		}(u.ID)
	}
	wg.Wait()
}
