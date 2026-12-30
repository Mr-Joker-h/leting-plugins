package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/internal/config"
	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/internal/state"
)

const (
	defaultQueueSize = 256
	maxRetryDelay    = 60 * time.Second
)

// DefaultRetryDelays is the exponential-ish retry schedule for delivery.
var DefaultRetryDelays = []time.Duration{time.Second, 5 * time.Second, 30 * time.Second}

// ErrBusy is returned when the delivery queue is full; the host will retry.
var ErrBusy = errors.New("通知推送队列已满，请稍后重试")

// ConfigError carries field-level configuration validation errors.
type ConfigError struct {
	Fields map[string]string
}

func (e *ConfigError) Error() string {
	return config.FirstFieldError(e.Fields)
}

// ServiceOptions customizes a Service (mostly for tests).
type ServiceOptions struct {
	QueueSize   int
	RetryDelays []time.Duration
	Channels    map[string]Channel
}

// EventOutcome summarizes what happened to an incoming host event.
type EventOutcome struct {
	Accepted  bool   `json:"accepted,omitempty"`
	Duplicate bool   `json:"duplicate,omitempty"`
	Skipped   bool   `json:"skipped,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type queuedDelivery struct {
	eventID string
	cfg     config.Config
	msg     Message
	ev      NotificationEvent
}

// Service validates events, filters them against configuration, and delivers
// them asynchronously through the selected channel with bounded retries.
type Service struct {
	st       *state.Store
	channels map[string]Channel
	queue    chan queuedDelivery
	retries  []time.Duration

	eventMu sync.Mutex

	startOnce sync.Once
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// NewService builds the notification delivery service.
func NewService(st *state.Store, opts ServiceOptions) *Service {
	queueSize := opts.QueueSize
	if queueSize <= 0 {
		queueSize = defaultQueueSize
	}
	retries := opts.RetryDelays
	if retries == nil {
		retries = append([]time.Duration(nil), DefaultRetryDelays...)
	}
	channels := opts.Channels
	if channels == nil {
		channels = map[string]Channel{
			config.ChannelTelegram: NewTelegram(),
		}
	}
	return &Service{
		st:       st,
		channels: channels,
		queue:    make(chan queuedDelivery, queueSize),
		retries:  append([]time.Duration(nil), retries...),
	}
}

// Start launches the background delivery worker.
func (s *Service) Start(ctx context.Context) {
	s.startOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		s.ctx, s.cancel = context.WithCancel(ctx)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.loop(s.ctx)
		}()
	})
}

// Stop stops the background worker and waits briefly for it to finish.
func (s *Service) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// Channels returns the channel registry metadata.
func (s *Service) Channels() []config.ChannelInfo {
	return append([]config.ChannelInfo(nil), config.Channels...)
}

func fallbackEventID(ev NotificationEvent) string {
	if ev.NotificationID > 0 {
		return fmt.Sprintf("notification:%d", ev.NotificationID)
	}
	if len(ev.Kind) > 0 || len(ev.Title) > 0 || len(ev.CreatedAt) > 0 {
		return "notification:" + ev.CreatedAt + ":" + ev.Kind + ":" + ev.Title
	}
	return ""
}

// HandleNotificationEvent acknowledges a notification.created event quickly
// and enqueues asynchronous delivery when the filters match.
func (s *Service) HandleNotificationEvent(eventID string, ev NotificationEvent) (EventOutcome, error) {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		eventID = fallbackEventID(ev)
	}
	s.eventMu.Lock()
	defer s.eventMu.Unlock()
	if eventID != "" && s.st.HasProcessedEvent(eventID) {
		return EventOutcome{Duplicate: true}, nil
	}
	cfg := s.st.Config()
	if eventID == "" {
		eventID = "notification:" + strings.TrimSpace(ev.CreatedAt) + ":" + strings.TrimSpace(ev.Title)
	}
	if strings.TrimSpace(ev.Title) == "" && strings.TrimSpace(ev.Content) == "" {
		if eventID != "" {
			_ = s.st.MarkEventProcessed(eventID)
		}
		s.recordSkip(eventID, ev, cfg, "invalid_event")
		return EventOutcome{Skipped: true, Reason: "invalid_event"}, nil
	}
	ok, reason := ShouldDeliver(cfg, ev)
	if !ok {
		if eventID != "" {
			_ = s.st.MarkEventProcessed(eventID)
		}
		s.recordSkip(eventID, ev, cfg, reason)
		return EventOutcome{Skipped: true, Reason: reason}, nil
	}
	msg := BuildMessage(cfg, ev)
	msg.EventID = eventID
	item := queuedDelivery{eventID: eventID, cfg: cfg, msg: msg, ev: ev}
	select {
	case s.queue <- item:
	default:
		return EventOutcome{}, ErrBusy
	}
	if eventID != "" {
		_ = s.st.MarkEventProcessed(eventID)
	}
	return EventOutcome{Accepted: true}, nil
}

func logTitle(title string) string {
	title = strings.TrimSpace(title)
	runes := []rune(title)
	if len(runes) > 200 {
		return string(runes[:200]) + "…"
	}
	return title
}

func (s *Service) recordSkip(eventID string, ev NotificationEvent, cfg config.Config, reason string) {
	_, _ = s.st.AppendLog(state.DeliveryLog{
		EventID:  eventID,
		Kind:     ev.Kind,
		Title:    logTitle(ev.Title),
		Audience: NormalizeAudience(ev),
		Channel:  cfg.Channel,
		Status:   "skipped",
		Error:    SkipReasonText(reason),
	})
}

func (s *Service) loop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case item := <-s.queue:
			s.deliver(ctx, item)
		}
	}
}

func (s *Service) deliver(ctx context.Context, item queuedDelivery) {
	ch := s.channels[item.cfg.Channel]
	if ch == nil {
		_, _ = s.st.AppendLog(state.DeliveryLog{
			EventID:  item.eventID,
			Kind:     item.msg.Kind,
			Title:    logTitle(item.msg.Title),
			Audience: item.msg.Audience,
			Channel:  item.cfg.Channel,
			Status:   "failed",
			Attempts: 0,
			Error:    "当前通知渠道尚未实现",
		})
		return
	}
	attempts := 0
	var lastErr error
	maxAttempts := 1 + len(s.retries)
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return
		}
		if attempt > 0 {
			delay := s.retries[attempt-1]
			if ra := RetryAfter(lastErr); ra > delay {
				delay = ra
			}
			if delay > maxRetryDelay {
				delay = maxRetryDelay
			}
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}
		attempts++
		res, err := ch.Send(ctx, item.cfg, item.msg)
		if err == nil {
			_, _ = s.st.AppendLog(state.DeliveryLog{
				EventID:   item.eventID,
				Kind:      item.msg.Kind,
				Title:     logTitle(item.msg.Title),
				Audience:  item.msg.Audience,
				Channel:   item.cfg.Channel,
				Status:    "sent",
				Attempts:  attempts,
				MessageID: res.MessageID,
			})
			return
		}
		lastErr = err
		if !IsRetryable(err) {
			break
		}
	}
	msg := "推送失败"
	if lastErr != nil {
		msg = sanitizeError(lastErr.Error(), item.cfg)
	}
	_, _ = s.st.AppendLog(state.DeliveryLog{
		EventID:  item.eventID,
		Kind:     item.msg.Kind,
		Title:    logTitle(item.msg.Title),
		Audience: item.msg.Audience,
		Channel:  item.cfg.Channel,
		Status:   "failed",
		Attempts: attempts,
		Error:    msg,
	})
}

func sanitizeError(msg string, cfg config.Config) string {
	if token := strings.TrimSpace(cfg.TelegramBotToken); token != "" {
		msg = strings.ReplaceAll(msg, token, "***")
	}
	if len([]rune(msg)) > 500 {
		msg = string([]rune(msg)[:500]) + "…"
	}
	return msg
}

// TestSend validates the saved configuration (requiring credentials even when
// the master switch is off) and sends a synchronous test notification.
func (s *Service) TestSend(ctx context.Context, title, content string) (SendResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := s.st.Config()
	testCfg := cfg
	testCfg.Enabled = true
	if fields := config.Validate(testCfg); len(fields) > 0 {
		return SendResult{}, &ConfigError{Fields: fields}
	}
	ch := s.channels[testCfg.Channel]
	if ch == nil {
		return SendResult{}, &SendError{Message: "当前通知渠道尚未实现"}
	}
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	if title == "" {
		title = "乐听通知测试"
	}
	if content == "" {
		content = "这是一条来自乐听通知插件的测试消息。"
	}
	msg := Message{Kind: "test", Title: title, Content: content, Audience: "admin"}
	res, err := ch.Send(ctx, testCfg, msg)
	entry := state.DeliveryLog{
		Kind:      "test",
		Title:     logTitle(title),
		Audience:  "admin",
		Channel:   testCfg.Channel,
		Status:    "sent",
		Attempts:  1,
		Test:      true,
		MessageID: res.MessageID,
	}
	if err != nil {
		entry.Status = "failed"
		entry.Error = sanitizeError(err.Error(), testCfg)
	}
	_, _ = s.st.AppendLog(entry)
	return res, err
}

// ConfigValidate exposes validation for the server config handler.
func ConfigValidate(cfg config.Config) map[string]string {
	return config.Validate(cfg)
}
