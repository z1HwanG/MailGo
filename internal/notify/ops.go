package notify

import (
	"context"
	"errors"
)

// SendOps delivers an operational alert/recovery message only to enabled channels.
// The caller supplies a bounded context and non-sensitive fixed message text.
// dispatched reports whether at least one enabled channel actually accepted the send.
// err may still be non-nil when only a subset of channels failed; callers log it redacted.
func (n *Notifier) SendOps(ctx context.Context, event, title, body string) (dispatched bool, err error) {
	if n == nil || n.db == nil {
		return false, errors.New("notify settings unavailable")
	}
	channels, err := LoadChannels(ctx, n.db)
	if err != nil {
		return false, err
	}
	enabled := make([]Config, 0, len(channels))
	for _, cfg := range channels {
		if cfg.Enabled {
			enabled = append(enabled, cfg)
		}
	}
	if len(enabled) == 0 {
		return false, nil
	}
	okCount, err := n.sendAllCount(ctx, enabled, title, body, map[string]any{"event": event})
	return okCount > 0, err
}
