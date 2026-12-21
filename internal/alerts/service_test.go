package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lan/meta-gateway/internal/domain"
	"github.com/lan/meta-gateway/internal/store"
	"github.com/lan/meta-gateway/internal/webhook"
)

// recordingNotifier captures SendAlert invocations.
type recordingNotifier struct {
	alerts   []string
	messages []string
}

func (n *recordingNotifier) SendAlert(_ context.Context, _ webhook.AlertLevel, title string, message string) bool {
	n.alerts = append(n.alerts, "alert")
	n.messages = append(n.messages, title+"\n"+message)
	return true
}

func TestOperatorEvaluation(t *testing.T) {
	cases := []struct {
		op        string
		value     float64
		threshold float64
		want      bool
	}{
		{"gt", 0.9, 0.8, true},
		{"gt", 0.8, 0.8, false},
		{"gte", 0.8, 0.8, true},
		{"lt", 0.7, 0.8, true},
		{"lte", 0.8, 0.8, true},
		{"eq", 0.5, 0.5, true},
		{"neq", 0.5, 0.6, true},
		{"gt", 0.5, 0.8, false},
	}
	for _, c := range cases {
		if got := evalOperator(c.op, c.value, c.threshold); got != c.want {
			t.Fatalf("evalOperator(%s, %v, %v) = %v, want %v", c.op, c.value, c.threshold, got, c.want)
		}
	}
}

func TestValidateRule(t *testing.T) {
	ok := &store.AlertRule{Name: "r", Metric: MetricRequestFailRate, Operator: "gt", Threshold: 0.1}
	if err := ValidateRule(ok); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
	if err := ValidateRule(&store.AlertRule{Name: "", Metric: MetricRequestFailRate, Operator: "gt"}); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := ValidateRule(&store.AlertRule{Name: "r", Metric: "no_such_metric", Operator: "gt"}); err == nil {
		t.Fatal("unknown metric accepted")
	}
	if err := ValidateRule(&store.AlertRule{Name: "r", Metric: MetricRequestFailRate, Operator: "~"}); err == nil {
		t.Fatal("unknown operator accepted")
	}
}

// TestTickFiresAfterSustained: rule fires only after sustained ticks and
// respects the cooldown.
func TestTickFiresAfterSustained(t *testing.T) {
	db, err := store.OpenTest(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Seed the fail-rate metric: one failed + one ok request inside the window.
	fail := &domain.ProxyLog{RequestID: "a-fail", ChannelID: 1, Status: 500, ErrorBrief: "upstream_status_500"}
	ok := &domain.ProxyLog{RequestID: "a-ok", ChannelID: 1, Status: 200}
	if _, err := db.ProxyLog.Insert(fail); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ProxyLog.Insert(ok); err != nil {
		t.Fatal(err)
	}
	if err := db.AlertRule.Upsert(&store.AlertRule{
		Name: "fail rate", Metric: MetricRequestFailRate, Operator: "gt",
		Threshold: 0.1, WindowSeconds: 3600, SustainedSeconds: 120, CooldownSeconds: 900,
		Level: "warning", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	rec := &recordingNotifier{}
	s := New(db, nil)
	s.notifier = rec
	base := time.Now()
	s.now = func() time.Time { return base }
	ctx := context.Background()
	// First tick: condition true but not sustained yet.
	s.Tick(ctx)
	if len(rec.alerts) != 0 {
		t.Fatalf("alert fired before sustained: %d", len(rec.alerts))
	}
	// Second tick still before sustained (60s < 120s).
	s.now = func() time.Time { return base.Add(60 * time.Second) }
	s.Tick(ctx)
	if len(rec.alerts) != 0 {
		t.Fatalf("alert fired before sustained (2nd tick): %d", len(rec.alerts))
	}
	// Third tick crosses the sustained window.
	s.now = func() time.Time { return base.Add(120 * time.Second) }
	s.Tick(ctx)
	if len(rec.alerts) != 1 {
		t.Fatalf("alert did not fire after sustained: %d", len(rec.alerts))
	}
	// Condition still true but cooldown (900s) not elapsed: no repeat.
	s.now = func() time.Time { return base.Add(180 * time.Second) }
	s.Tick(ctx)
	if len(rec.alerts) != 1 {
		t.Fatalf("alert repeated inside cooldown: %d", len(rec.alerts))
	}
	// After the cooldown, it may fire again.
	s.now = func() time.Time { return base.Add(1800 * time.Second) }
	s.Tick(ctx)
	if len(rec.alerts) != 2 {
		t.Fatalf("alert did not re-fire after cooldown: %d", len(rec.alerts))
	}
	// Condition clears → sustained resets.
	if _, err := db.Exec(`DELETE FROM proxy_logs WHERE request_id = 'a-fail'`); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return base.Add(2000 * time.Second) }
	s.Tick(ctx)
	if len(rec.alerts) != 2 {
		t.Fatalf("alert fired after condition cleared: %d", len(rec.alerts))
	}
}

// TestAlertMessageIncludesFailRateDetail: a request_fail_rate notification must
// name the channels and error kinds behind the number, otherwise the operator
// cannot tell what actually broke.
func TestAlertMessageIncludesFailRateDetail(t *testing.T) {
	db, err := store.OpenTest(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	channelID, err := db.Channel.Create(&domain.Channel{Name: "野鸡站", Status: domain.StatusEnabled})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ProxyLog.Insert(&domain.ProxyLog{RequestID: "f1", ChannelID: channelID, Status: 502, ErrorBrief: "upstream_status_502"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ProxyLog.Insert(&domain.ProxyLog{RequestID: "o1", ChannelID: channelID, Status: 200}); err != nil {
		t.Fatal(err)
	}
	if err := db.AlertRule.Upsert(&store.AlertRule{
		Name: "fail rate", Metric: MetricRequestFailRate, Operator: "gt",
		Threshold: 0.1, WindowSeconds: 3600, CooldownSeconds: 900,
		Level: "warning", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	rec := &recordingNotifier{}
	s := New(db, nil)
	s.notifier = rec
	s.Tick(context.Background())
	if len(rec.messages) != 1 {
		t.Fatalf("alerts fired: %d", len(rec.messages))
	}
	msg := rec.messages[0]
	for _, want := range []string{"窗口内请求 2 次，失败 1 次", "野鸡站", "upstream_status_502"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("notification missing %q:\n%s", want, msg)
		}
	}
}

// TestAlertMessageIncludesChannelErrorDetail: channel_error notifications list
// the failing channels with their probe failure category.
func TestAlertMessageIncludesChannelErrorDetail(t *testing.T) {
	db, err := store.OpenTest(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	channelID, err := db.Channel.Create(&domain.Channel{Name: "野鸡站", Status: domain.StatusEnabled})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Channel.RecordProbeFailure(channelID, time.Now(), domain.CategoryUpstreamFailure); err != nil {
		t.Fatal(err)
	}
	if err := db.AlertRule.Upsert(&store.AlertRule{
		Name: "probe fail", Metric: MetricChannelError, Operator: "eq",
		Threshold: 1, WindowSeconds: 300, CooldownSeconds: 900,
		Level: "error", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	rec := &recordingNotifier{}
	s := New(db, nil)
	s.notifier = rec
	s.Tick(context.Background())
	if len(rec.messages) != 1 {
		t.Fatalf("alerts fired: %d", len(rec.messages))
	}
	msg := rec.messages[0]
	for _, want := range []string{"野鸡站", "探测失败 (upstream_failure)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("notification missing %q:\n%s", want, msg)
		}
	}
}

// TestAlertMessageIncludesModelChangeDetail: model_change_removed notifications
// name the channel, the vanished model and the routes it affects.
func TestAlertMessageIncludesModelChangeDetail(t *testing.T) {
	db, err := store.OpenTest(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	channelID, err := db.Channel.Create(&domain.Channel{
		Name: "野鸡站", Status: domain.StatusEnabled, ModelSyncMode: domain.ModelSyncModeManual,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.DiscoveredModel.Reconcile(ctx, store.ReconcileInput{ChannelID: channelID, Models: []string{"gone-model", "keep"}}); err != nil {
		t.Fatal(err)
	}
	routeID, err := db.Route.Create(&domain.Route{ModelPattern: "gone-model", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.RouteMember.Create(&domain.RouteMember{RouteID: routeID, ChannelID: channelID, Weight: 100, Enabled: true, Auto: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DiscoveredModel.Reconcile(ctx, store.ReconcileInput{ChannelID: channelID, Models: []string{"keep"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.AlertRule.Upsert(&store.AlertRule{
		Name: "model removed", Metric: MetricModelChangeRemoved, Operator: "gt",
		Threshold: 0, WindowSeconds: 3600, CooldownSeconds: 900,
		Level: "warning", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	rec := &recordingNotifier{}
	s := New(db, nil)
	s.notifier = rec
	s.Tick(ctx)
	if len(rec.messages) != 1 {
		t.Fatalf("alerts fired: %d", len(rec.messages))
	}
	msg := rec.messages[0]
	for _, want := range []string{"野鸡站", "gone-model", "影响路由: gone-model"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("notification missing %q:\n%s", want, msg)
		}
	}
}
