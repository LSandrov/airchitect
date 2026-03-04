package main

import (
	"fmt"
	"log"

	"gonum.org/v1/gonum/graph/simple"
	"gonum.org/v1/gonum/graph/topo"
	"gopkg.in/yaml.v3"
)

const (
	maxConfigSize = 1 << 20 // 1 MiB — лимит размера конфига (SSRF/Resource exhaustion)
)

// serviceDecode используется для разбора YAML с полями latency/latency_ms и timeout/timeout_ms (workspace.example.yaml).
type serviceDecode struct {
	Type      string `yaml:"type"`
	Latency   int    `yaml:"latency"`
	LatencyMs int    `yaml:"latency_ms"`
	Timeout   int    `yaml:"timeout"`
	TimeoutMs int    `yaml:"timeout_ms"`
}

// UnmarshalYAML поддерживает оба формата: latency/timeout и latency_ms/timeout_ms.
func (s *Service) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var d serviceDecode
	if err := unmarshal(&d); err != nil {
		return err
	}
	s.Type = d.Type
	s.Latency = d.Latency
	if d.LatencyMs != 0 {
		s.Latency = d.LatencyMs
	}
	s.Timeout = d.Timeout
	if d.TimeoutMs != 0 {
		s.Timeout = d.TimeoutMs
	}
	return nil
}

type Service struct {
	ID      string `yaml:"-"`
	Type    string `yaml:"type"`
	Latency int    `yaml:"latency"`
	Timeout int    `yaml:"timeout"`
}

type Relation struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
	Mode string `yaml:"mode"` // sync | async
}

type Config struct {
	Services  map[string]Service `yaml:"services"`
	Relations []Relation         `yaml:"relations"`
}

type ArchAnalyzer struct {
	Cfg     Config
	Graph   *simple.DirectedGraph
	IDMap   map[string]int64
	NodeMap map[int64]Service
}

func NewAnalyzer(data []byte) (*ArchAnalyzer, error) {
	if len(data) > maxConfigSize {
		return nil, fmt.Errorf("config size %d exceeds limit %d", len(data), maxConfigSize)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	g := simple.NewDirectedGraph()
	idMap := make(map[string]int64)
	nodeMap := make(map[int64]Service)
	var idx int64

	for id, svc := range cfg.Services {
		svc.ID = id
		idx++
		idMap[id] = idx
		nodeMap[idx] = svc
		g.AddNode(simple.Node(idx))
	}

	for _, rel := range cfg.Relations {
		fromID, okFrom := idMap[rel.From]
		toID, okTo := idMap[rel.To]
		if !okFrom {
			return nil, fmt.Errorf("relation references unknown service %q", rel.From)
		}
		if !okTo {
			return nil, fmt.Errorf("relation references unknown service %q", rel.To)
		}
		g.SetEdge(g.NewEdge(simple.Node(fromID), simple.Node(toID)))
	}

	return &ArchAnalyzer{cfg, g, idMap, nodeMap}, nil
}

// CheckCycles ищет петли, которые ведут к бесконечным рекурсиям
func (a *ArchAnalyzer) CheckCycles() {
	cycles := topo.DirectedCyclesIn(a.Graph)
	if len(cycles) > 0 {
		fmt.Printf("❌ Найдено циклов: %d\n", len(cycles))
		for _, c := range cycles {
			for _, n := range c {
				fmt.Printf("%s -> ", a.NodeMap[n.ID()].ID)
			}
			fmt.Println(a.NodeMap[c[0].ID()].ID)
		}
	} else {
		fmt.Println("✅ Синхронных циклов не обнаружено.")
	}
}

// DryRunLatency считает задержку только по sync путям
func (a *ArchAnalyzer) DryRunLatency(startID string) {
	fmt.Printf("\n--- Dry Run для точки входа: %s ---\n", startID)

	gateway := a.Cfg.Services[startID]

	// Рекурсивный обход задержек
	var walk func(currID string, currentPath int)
	walk = func(currID string, currentPath int) {
		svc := a.Cfg.Services[currID]
		total := currentPath + svc.Latency

		if total > gateway.Timeout && gateway.Timeout > 0 {
			fmt.Printf("⚠️  ALERT: Путь превысил таймаут %s! Текущая сумма: %dms\n", startID, total)
		}

		for _, rel := range a.Cfg.Relations {
			if rel.From == currID && rel.Mode == "sync" {
				fmt.Printf("  %s (%dms) --sync--> %s\n", currID, svc.Latency, rel.To)
				walk(rel.To, total)
			}
		}
	}

	walk(startID, 0)
}

// EntryPoints возвращает ID сервисов, от которых запускать DryRunLatency: type=="gateway" или нет входящих рёбер.
func (a *ArchAnalyzer) EntryPoints() []string {
	hasIncoming := make(map[string]bool)
	for _, rel := range a.Cfg.Relations {
		hasIncoming[rel.To] = true
	}
	var out []string
	for id := range a.Cfg.Services {
		if a.Cfg.Services[id].Type == "gateway" || !hasIncoming[id] {
			out = append(out, id)
		}
	}
	return out
}

// AnalyzeArchitecture парсит и анализирует переданные данные конфига (YAML). Данные файла должен читать вызывающий код.
func AnalyzeArchitecture(data []byte) {
	if len(data) == 0 {
		log.Fatal("analyzer: config data is required, pass file contents from caller")
	}
	analyzer, err := NewAnalyzer(data)
	if err != nil {
		log.Fatal(err)
	}

	analyzer.CheckCycles()

	for _, id := range analyzer.EntryPoints() {
		analyzer.DryRunLatency(id)
	}
}
