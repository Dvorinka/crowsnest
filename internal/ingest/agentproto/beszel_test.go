package agentproto

import (
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

func TestDecodeBeszelJSONAndCBOR(t *testing.T) {
	now := time.Unix(1700000000, 0)
	js := []byte(`{"hostname":"beszel-1","cores":4,"uptime":3600,"os":"linux","arch":"amd64","v":"0.9.1","stats":{"cpu":33.5,"m":16,"mu":8,"mp":50,"d":100,"du":40,"dp":40,"nr":1.5,"ns":0.5,"la":[1.2,0.8,0.6],"t":{"cpu":58.5}},"containers":[{"name":"caddy","image":"caddy:2","status":"running","cpu":4.2,"memory":128,"net":0.5}]}`)
	got, err := DecodeBeszel(js, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hostname != "beszel-1" || got.CPUPct != 33.5 || got.MemPct != 50 || got.Load1 != 1.2 || len(got.Containers) != 1 || got.Containers[0].Name != "caddy" {
		t.Fatalf("unexpected decoded JSON beszel sample: %+v", got)
	}
	raw, err := cbor.Marshal(BeszelFrame{
		Hostname: "beszel-cbor",
		Cores:    8,
		Stats:    BeszelSystemStats{CPU: 21.0, Mem: 32, MemUsed: 16, MemPct: 50},
	})
	if err != nil {
		t.Fatal(err)
	}
	got2, err := DecodeBeszel(raw, now)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Hostname != "beszel-cbor" || got2.Cores != 8 || got2.CPUPct != 21.0 {
		t.Fatalf("unexpected decoded CBOR beszel sample: %+v", got2)
	}
}
