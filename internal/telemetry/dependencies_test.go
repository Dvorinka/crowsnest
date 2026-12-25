package telemetry

import "testing"

func TestDeriveDependencyClassificationAndTargetPrecedence(t *testing.T) {
	cases := []struct {
		name string
		attr map[string]string
		want Dependency
		ok   bool
	}{
		{"database namespace beats host", map[string]string{"db.system": "postgresql", "db.namespace": "shop", "server.address": "db.internal"}, Dependency{"database", "postgresql", "shop"}, true},
		{"database legacy name", map[string]string{"db.system.name": "redis", "db.name": "cache"}, Dependency{"database", "redis", "cache"}, true},
		{"database host fallback", map[string]string{"db.system": "mysql", "server.address": "mysql.local:3306"}, Dependency{"database", "mysql", "mysql.local"}, true},
		{"queue destination", map[string]string{"messaging.system": "kafka", "messaging.destination.name": "orders.created", "server.address": "broker"}, Dependency{"queue", "kafka", "orders.created"}, true},
		{"queue legacy destination", map[string]string{"messaging.system": "rabbitmq", "messaging.destination": "events"}, Dependency{"queue", "rabbitmq", "events"}, true},
		{"rpc service", map[string]string{"rpc.system": "grpc", "rpc.service": "billing.Billing", "server.address": "billing.local"}, Dependency{"rpc", "grpc", "billing.billing"}, true},
		{"rpc host fallback", map[string]string{"rpc.system": "grpc", "server.address": "billing.local"}, Dependency{"rpc", "grpc", "billing.local"}, true},
		{"http host scrubbed from full url", map[string]string{"http.request.method": "GET", "url.full": "https://user:pass@api.example.com:8443/v1/orders?token=secret"}, Dependency{"http", "http", "api.example.com"}, true},
		{"http peer service fallback", map[string]string{"http.request.method": "GET", "peer.service": "payments"}, Dependency{"http", "http", "payments"}, true},
		{"genai host then provider", map[string]string{"gen_ai.provider.name": "openai", "server.address": "api.openai.com", "http.route": "/ignored"}, Dependency{"http", "openai", "api.openai.com"}, true},
		{"genai provider fallback", map[string]string{"gen_ai.system": "anthropic", "gen_ai.request.model": "claude"}, Dependency{"http", "anthropic", "anthropic"}, true},
		{"server route is not dependency", map[string]string{"http.route": "/orders", "http.request.method": "GET"}, Dependency{}, false},
		{"nothing", map[string]string{}, Dependency{}, false},
	}
	for _, tc := range cases {
		got, ok := DeriveDependency(tc.attr)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("%s: got (%+v,%v), want (%+v,%v)", tc.name, got, ok, tc.want, tc.ok)
		}
		if ok && got.Key() == "" {
			t.Fatalf("%s: empty key", tc.name)
		}
	}
}
