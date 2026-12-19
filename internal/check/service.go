package check

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/eclipse/paho.golang/packets"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	health "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var errInvalidServiceTarget = errors.New("invalid service target")
var errMQTTConnect = errors.New("MQTT broker connection failed")

func parseServiceURL(target, plain, secure, plainPort, securePort string) (*url.URL, string, error) {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != plain && u.Scheme != secure) || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, "", errInvalidServiceTarget
	}
	port := u.Port()
	if port == "" {
		port = plainPort
		if u.Scheme == secure {
			port = securePort
		}
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return nil, "", errInvalidServiceTarget
	}
	return u, net.JoinHostPort(u.Hostname(), port), nil
}

func grpcTarget(target string) (*url.URL, string, error) {
	u, addr, err := parseServiceURL(target, "grpc", "grpcs", "50051", "443")
	if err != nil || u.User != nil {
		return nil, "", errInvalidServiceTarget
	}
	return u, addr, nil
}

func ValidGRPCTarget(target string) bool {
	_, _, err := grpcTarget(target)
	return err == nil
}

func runGRPC(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	u, addr, err := grpcTarget(m.Target)
	if err != nil {
		return down(err, nil, start)
	}
	service := strings.TrimPrefix(u.Path, "/")
	details := map[string]any{"service": service}
	transport := insecure.NewCredentials()
	if u.Scheme == "grpcs" {
		transport = credentials.NewTLS(&tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
	}
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(transport),
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", address)
		}), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(4096)))
	if err != nil {
		return down(errors.New("could not initialize gRPC client"), details, start)
	}
	defer conn.Close()
	response, err := health.NewHealthClient(conn).Check(ctx, &health.HealthCheckRequest{Service: service})
	if err != nil {
		return down(fmt.Errorf("gRPC health check failed: %s", status.Code(err)), details, start)
	}
	details["healthStatus"] = response.GetStatus().String()
	if response.GetStatus() != health.HealthCheckResponse_SERVING {
		return down(fmt.Errorf("gRPC service returned %s", response.GetStatus()), details, start)
	}
	return up(details, start)
}

func runMQTT(ctx context.Context, m store.Monitor, dialer *safenet.Dialer) Outcome {
	start := time.Now()
	if !ValidProfileName(m.Target) {
		return down(errors.New("invalid MQTT connection profile"), nil, start)
	}
	details := map[string]any{"profile": m.Target}
	key := "CROWSNEST_MONITOR_MQTT_" + m.Target
	target := os.Getenv(key)
	if target == "" {
		return down(fmt.Errorf("connection profile %s is not set on the worker", key), details, start)
	}
	u, addr, err := parseServiceURL(target, "mqtt", "mqtts", "1883", "8883")
	if err != nil || (u.Path != "" && u.Path != "/") {
		return down(errors.New("invalid MQTT connection profile"), details, start)
	}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return down(errMQTTConnect, details, start)
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	var stream net.Conn = conn
	if u.Scheme == "mqtts" {
		stream = tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
	}
	maxPacketSize := uint32(4096)
	connect := &packets.Connect{
		ProtocolName: "MQTT", ProtocolVersion: 5, CleanStart: true, ClientID: id.New("crowsnest"),
		Properties: &packets.Properties{MaximumPacketSize: &maxPacketSize},
	}
	if u.User != nil {
		connect.Username, connect.UsernameFlag = u.User.Username(), true
		password, present := u.User.Password()
		connect.Password, connect.PasswordFlag = []byte(password), present
	}
	if _, err := connect.WriteTo(stream); err != nil {
		return down(errMQTTConnect, details, start)
	}
	ack, err := readMQTTConnack(bufio.NewReader(stream))
	if err != nil {
		return down(errMQTTConnect, details, start)
	}
	details["reasonCode"] = ack.ReasonCode
	if ack.ReasonCode != packets.ConnackSuccess {
		return down(fmt.Errorf("MQTT broker refused connection (reason %d)", ack.ReasonCode), details, start)
	}
	_, _ = (&packets.Disconnect{Properties: &packets.Properties{}}).WriteTo(stream)
	return up(details, start)
}

func readMQTTConnack(r *bufio.Reader) (*packets.Connack, error) {
	// Bound message length before handing the response to the packet decoder.
	header, err := r.Peek(3)
	if err != nil || header[0] != packets.CONNACK<<4 {
		return nil, errMQTTConnect
	}
	length := int(header[1] & 127)
	if header[1]&128 != 0 {
		if header[2]&128 != 0 {
			return nil, errMQTTConnect
		}
		length += int(header[2]) << 7
	}
	if length < 3 || length > 4096 {
		return nil, errMQTTConnect
	}
	pkt, err := packets.ReadPacket(r)
	if err != nil {
		return nil, err
	}
	ack, ok := pkt.Content.(*packets.Connack)
	if !ok {
		return nil, errMQTTConnect
	}
	return ack, nil
}
