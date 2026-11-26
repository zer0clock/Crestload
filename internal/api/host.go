package api

import (
	"net/http"
	"strconv"
	"time"

	"gostress/internal/model"
)

func (s *Server) handleHost(w http.ResponseWriter, r *http.Request) {
	if s.opts.Host == nil {
		writeError(w, http.StatusServiceUnavailable, "host_unavailable", "host monitor is not running")
		return
	}
	window := 300
	if raw := r.URL.Query().Get("window"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			window = n
		}
	}
	if window < 30 {
		window = 30
	}
	if window > 900 {
		window = 900
	}
	current, _ := s.opts.Host.Current()
	series := s.opts.Host.Series(window)
	env := s.systemEnvironment()
	info := s.opts.Host.StaticInfo()
	if info.CPUModel != "" {
		env.CPUModel = info.CPUModel
	}
	if info.MemoryTotalMB > 0 {
		env.MemoryTotalMB = info.MemoryTotalMB
	}
	if info.KernelVersion != "" {
		env.KernelVersion = info.KernelVersion
	}
	if info.UptimeSeconds > 0 {
		env.UptimeSeconds = info.UptimeSeconds
	}
	writeJSON(w, http.StatusOK, model.HostSnapshot{
		Current:         current,
		Series:          series,
		IntervalSeconds: 1,
		WindowSeconds:   window,
		Environment:     env,
	})
}

func (s *Server) handleHostStream(w http.ResponseWriter, r *http.Request) {
	if s.opts.Host == nil {
		writeError(w, http.StatusServiceUnavailable, "host_unavailable", "host monitor is not running")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "stream_unsupported", "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	seq := int64(0)
	if current, ok := s.opts.Host.Current(); ok {
		seq++
		_ = writeSSE(w, "host", seq, map[string]any{"current": current, "point": current.ToPoint(current.SampledAt.Unix())})
		flusher.Flush()
	}
	ch, unsub, err := s.subscribeHost()
	if err != nil {
		_ = writeSSE(w, "error", 0, map[string]any{"message": err.Error()})
		flusher.Flush()
		return
	}
	defer unsub()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case current, ok := <-ch:
			if !ok {
				return
			}
			seq++
			ts := current.SampledAt.Unix()
			if ts <= 0 {
				ts = time.Now().Unix()
			}
			if err := writeSSE(w, "host", seq, map[string]any{
				"current": current,
				"point":   current.ToPoint(ts),
			}); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) subscribeHost() (<-chan model.SystemSnapshot, func(), error) {
	ch, unsub := s.opts.Host.Subscribe()
	return ch, unsub, nil
}

func (s *Server) systemEnvironment() model.Environment {
	if s.opts.Environment != nil {
		return s.opts.Environment()
	}
	info := s.opts.Host.StaticInfo()
	return model.Environment{
		Hostname: info.Hostname, OS: info.OS, Arch: info.Arch,
		CPUs: info.CPUCores, CPUModel: info.CPUModel,
		MemoryTotalMB: info.MemoryTotalMB, KernelVersion: info.KernelVersion,
		UptimeSeconds: info.UptimeSeconds, StartedAt: time.Now(),
	}
}
