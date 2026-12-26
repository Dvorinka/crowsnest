package grafana

import (
	"strings"
	"testing"
)

func FuzzParse(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"dashboard":{"title":"Node overview","description":"Imported from Grafana","tags":["node","prod"],"templating":{"list":[{"name":"instance","type":"query","label":"Instance","query":{"query":"label_values(node_uname_info, instance)"},"current":{"value":"web-1"}},{"name":"step","type":"interval","query":"1m,5m,15m","current":{"value":"5m"}},{"name":"env","type":"custom","query":"prod,staging","current":{"value":"prod"}},{"name":"cluster","type":"constant","query":"pve"},{"name":"ds","type":"datasource","query":"prometheus"}]},"panels":[{"type":"row","title":"CPU","gridPos":{"x":0,"y":0,"w":24,"h":1},"panels":[{"type":"timeseries","title":"CPU","gridPos":{"x":0,"y":1,"w":12,"h":8},"targets":[{"expr":"100 - avg(rate(node_cpu_seconds_total{mode=\"idle\", instance=\"$instance\"}[5m])) * 100"}],"fieldConfig":{"defaults":{"unit":"percent"}}},{"type":"stat","title":"Cores","gridPos":{"x":12,"y":1,"w":12,"h":8},"targets":[{"expr":"count(node_cpu_seconds_total{mode=\"idle\"})"}],"options":{"fillOpacity":10},"fieldConfig":{"defaults":{"unit":"none","thresholds":{"steps":[{"color":"green"},{"value":80,"color":"red"}]}}}}]},{"type":"worldmap","title":"Map","gridPos":{"x":0,"y":9,"w":24,"h":8},"targets":[{"expr":"up"}],"options":{"geo":true}},{"type":"text","title":"Note","gridPos":{"x":0,"y":17,"w":24,"h":3},"options":{"content":"Hello $instance"}},{"type":"timeseries","title":"Broken","gridPos":{"x":0,"y":20,"w":24,"h":6},"targets":[{"expr":"rate("}]}]}}`),
		[]byte(`[{"title":"A","panels":[{"type":"stat","title":"One","gridPos":{"x":22,"y":0,"w":4,"h":4},"targets":[{"expr":"up"}]}]},{"title":"B","panels":[{"type":"gauge","title":"Two","targets":[{"expr":"up"}]}]}]`),
		[]byte(`{"dash-one":{"title":"One","panels":[{"type":"table","title":"T","targets":[{"expr":"up"}]}]},"dash-two":{"title":"","panels":[{"type":"text","title":"T2"}]}}`),
		[]byte(`{"title":"Unicode ✓","panels":[{"type":"timeseries","title":"ünï日本語","targets":[{"expr":"rate(up{job=\"ünï✓\"}[5m])"}]}]}`),
		[]byte(`{"title":"Deep","panels":[{"type":"row","title":"r1","panels":[{"type":"row","title":"r2","panels":[{"type":"stat","title":"x","targets":[{"expr":"up"}]}]}]}]}`),
		[]byte(`{"title":"Bad","panels":[{"type":"text","title":"` + strings.Repeat("t", 400) + `","options":{"content":"` + strings.Repeat("c", 2000) + `"}}]}`),
		[]byte(`{"dashboard":{"title":"No panels"}}`),
		[]byte(`{"title":"No panels"}`),
		[]byte(`{"panels":[]}`),
		[]byte(`not json`),
		[]byte(`{`),
		[]byte(`[]`),
		[]byte(`null`),
		[]byte(``),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<18 {
			return
		}
		_, _, _ = Parse(raw)
	})
}
