package main

import (
	"os"
	"path/filepath"
	"testing"
)

const workspaceExampleYAML = `
services:
  gateway:
    latency_ms: 10
    timeout_ms: 500
    type: "stateless"

  order_service:
    latency_ms: 50
    timeout_ms: 1000
    type: "business_logic"

  payment_gw:
    latency_ms: 200
    timeout_ms: 3000

  notification_service:
    latency_ms: 5
    timeout_ms: 100

relations:
  - from: gateway
    to: order_service
    mode: "sync"
  - from: order_service
    to: payment_gw
    mode: "sync"
  - from: order_service
    to: notification_service
    mode: "async"
`

const legacyFormatYAML = `
services:
  gateway:
    type: gateway
    latency: 10
    timeout: 500
  order_service:
    type: business_logic
    latency: 50
    timeout: 1000
relations:
  - from: gateway
    to: order_service
    mode: "sync"
`

func TestNewAnalyzer_workspaceExampleFormat(t *testing.T) {
	a, err := NewAnalyzer([]byte(workspaceExampleYAML))
	if err != nil {
		t.Fatalf("NewAnalyzer(workspace.example format): %v", err)
	}
	if a == nil {
		t.Fatal("analyzer is nil")
	}
	if len(a.Cfg.Services) != 4 {
		t.Errorf("len(Services) = %d, want 4", len(a.Cfg.Services))
	}
	// latency_ms/timeout_ms должны попасть в Latency/Timeout
	gateway := a.Cfg.Services["gateway"]
	if gateway.Latency != 10 || gateway.Timeout != 500 {
		t.Errorf("gateway: Latency=%d Timeout=%d, want 10, 500", gateway.Latency, gateway.Timeout)
	}
	orderService := a.Cfg.Services["order_service"]
	if orderService.Latency != 50 || orderService.Timeout != 1000 {
		t.Errorf("order_service: Latency=%d Timeout=%d, want 50, 1000", orderService.Latency, orderService.Timeout)
	}
	paymentGW := a.Cfg.Services["payment_gw"]
	if paymentGW.Latency != 200 || paymentGW.Timeout != 3000 {
		t.Errorf("payment_gw: Latency=%d Timeout=%d, want 200, 3000", paymentGW.Latency, paymentGW.Timeout)
	}
	if len(a.Cfg.Relations) != 3 {
		t.Errorf("len(Relations) = %d, want 3", len(a.Cfg.Relations))
	}
}

func TestNewAnalyzer_legacyFormat(t *testing.T) {
	a, err := NewAnalyzer([]byte(legacyFormatYAML))
	if err != nil {
		t.Fatalf("NewAnalyzer(legacy format): %v", err)
	}
	gateway := a.Cfg.Services["gateway"]
	if gateway.Latency != 10 || gateway.Timeout != 500 {
		t.Errorf("gateway: Latency=%d Timeout=%d, want 10, 500", gateway.Latency, gateway.Timeout)
	}
	if gateway.Type != "gateway" {
		t.Errorf("gateway.Type = %q, want gateway", gateway.Type)
	}
}

func TestNewAnalyzer_invalidYAML(t *testing.T) {
	_, err := NewAnalyzer([]byte("invalid: yaml: ["))
	if err == nil {
		t.Error("NewAnalyzer(invalid YAML): expected error, got nil")
	}
}

func TestNewAnalyzer_fromWorkspaceExampleFile(t *testing.T) {
	// Запуск из корня репозитория или из backend — ищем workspace.example.yaml вверх по дереву
	dir, _ := os.Getwd()
	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, "../../../workspace.example.yaml")
		data, err := os.ReadFile(p)
		if err == nil {
			a, err := NewAnalyzer(data)
			if err != nil {
				t.Fatalf("NewAnalyzer(workspace.example.yaml): %v", err)
			}
			if len(a.Cfg.Services) == 0 {
				t.Error("parsed file has no services")
			}
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Skip("workspace.example.yaml not found in tree, skipping file test")
			return
		}
		dir = parent
	}
	t.Skip("workspace.example.yaml not found")
}

func TestEntryPoints(t *testing.T) {
	a, err := NewAnalyzer([]byte(workspaceExampleYAML))
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	eps := a.EntryPoints()
	// В workspace.example только gateway не имеет входящих рёбер
	if len(eps) != 1 {
		t.Errorf("EntryPoints() = %v, want exactly one entry (gateway)", eps)
	}
	if len(eps) > 0 && eps[0] != "gateway" {
		t.Errorf("EntryPoints()[0] = %q, want gateway", eps[0])
	}
}

func TestEntryPoints_gatewayType(t *testing.T) {
	a, err := NewAnalyzer([]byte(legacyFormatYAML))
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	eps := a.EntryPoints()
	// gateway по типу, order_service имеет входящее от gateway
	if len(eps) != 1 {
		t.Errorf("EntryPoints() = %v, want [gateway]", eps)
	}
	if len(eps) > 0 && eps[0] != "gateway" {
		t.Errorf("EntryPoints()[0] = %q, want gateway", eps[0])
	}
}

func TestCheckCycles_noCycles(t *testing.T) {
	a, err := NewAnalyzer([]byte(workspaceExampleYAML))
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	// Не паникует и не должен найти циклов
	a.CheckCycles()
}

func TestCheckCycles_withCycle(t *testing.T) {
	withCycle := `
services:
  a: { type: s, latency: 1, timeout: 10 }
  b: { type: s, latency: 1, timeout: 10 }
relations:
  - from: a
    to: b
    mode: sync
  - from: b
    to: a
    mode: sync
`
	a, err := NewAnalyzer([]byte(withCycle))
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	a.CheckCycles()
}

func TestDryRunLatency(t *testing.T) {
	a, err := NewAnalyzer([]byte(workspaceExampleYAML))
	if err != nil {
		t.Fatalf("NewAnalyzer: %v", err)
	}
	// Вызов не должен паниковать
	a.DryRunLatency("gateway")
}
