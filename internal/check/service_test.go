package check

import (
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/packets"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestGRPCHealthMonitor(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := grpc.NewServer()
	defer server.Stop()
	healthServer := health.NewServer()
	healthpb.RegisterHealthServer(server, healthServer)
	go server.Serve(listener)

	const service = "test.Service"
	monitor := store.Monitor{Type: "grpc", Target: "grpc://" + listener.Addr().String() + "/" + service, TimeoutSeconds: 2}
	deps := Deps{Dialer: &safenet.Dialer{AllowPrivate: true}}
	healthServer.SetServingStatus(service, healthpb.HealthCheckResponse_SERVING)
	if out := Run(t.Context(), monitor, deps); out.Status != "up" || out.Details["service"] != service {
		t.Fatalf("SERVING: %+v", out)
	}
	healthServer.SetServingStatus(service, healthpb.HealthCheckResponse_NOT_SERVING)
	if out := Run(t.Context(), monitor, deps); out.Status != "down" || out.Details["healthStatus"] != "NOT_SERVING" {
		t.Fatalf("NOT_SERVING: %+v", out)
	}
	if out := Run(t.Context(), monitor, Deps{}); out.Status != "down" {
		t.Fatalf("private address was allowed: %+v", out)
	}
}

func TestMQTTMonitorConnectsAndDisconnects(t *testing.T) {
	for _, tc := range []struct {
		reason byte
		want   string
	}{
		{packets.ConnackSuccess, "up"},
		{packets.ConnackNotAuthorized, "down"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			done := make(chan error, 1)
			go func() {
				done <- checkMQTTSession(listener, tc.reason)
			}()
			t.Setenv("CROWSNEST_MONITOR_MQTT_TEST", "mqtt://monitor:test-password@"+listener.Addr().String())
			out := Run(t.Context(), store.Monitor{Type: "mqtt", Target: "TEST", TimeoutSeconds: 2},
				Deps{Dialer: &safenet.Dialer{AllowPrivate: true}})
			_ = listener.Close()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if out.Status != tc.want || out.Details["reasonCode"] != tc.reason {
				t.Fatalf("got %+v, want %s", out, tc.want)
			}
		})
	}
}

func checkMQTTSession(listener net.Listener, reason byte) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	packet, err := packets.ReadPacket(conn)
	if err != nil {
		return err
	}
	connect, ok := packet.Content.(*packets.Connect)
	if !ok || connect.ProtocolVersion != 5 || !connect.CleanStart || connect.Username != "monitor" || string(connect.Password) != "test-password" {
		return fmt.Errorf("unexpected MQTT connect packet")
	}
	if _, err := (&packets.Connack{ReasonCode: reason, Properties: &packets.Properties{}}).WriteTo(conn); err != nil {
		return err
	}
	if reason != packets.ConnackSuccess {
		return nil
	}
	packet, err = packets.ReadPacket(conn)
	if err != nil {
		return err
	}
	if packet.Type != packets.DISCONNECT {
		return fmt.Errorf("expected DISCONNECT, got type %d", packet.Type)
	}
	return nil
}
