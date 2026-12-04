// Package testkafka starts a throwaway single-node Kafka (KRaft, the same image as
// docker-compose.yml) for integration tests.
package testkafka

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	image       = "apache/kafka:4.4.0"
	clientPort  = "9092/tcp"
	startScript = "/tmp/testkafka-start.sh"
	// Copied after the script: a copy is unpacked from a tar, so the script file can
	// exist before its content is written.
	startReady = "/tmp/testkafka-start.ready"
)

// Brokers starts Kafka in a container and returns its bootstrap address. The container
// is removed when the test ends. Tests calling it are skipped with -short.
//
// Kafka tells clients to reconnect to its advertised address, which must be the
// host-mapped port; that is only known after the container starts. So the container
// waits for a start script that is copied in once the port is mapped.
func Brokers(t *testing.T) []string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()

	var broker string
	ctr, err := testcontainers.Run(ctx, image,
		testcontainers.WithExposedPorts(clientPort),
		testcontainers.WithEnv(map[string]string{
			"KAFKA_NODE_ID":                                  "1",
			"KAFKA_PROCESS_ROLES":                            "broker,controller",
			"KAFKA_LISTENERS":                                "PLAINTEXT://:9092,CONTROLLER://:9093",
			"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
			"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
			"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@localhost:9093",
			"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
			"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
			"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
			"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS":         "0",
			"KAFKA_AUTO_CREATE_TOPICS_ENABLE":                "false",
		}),
		testcontainers.WithEntrypoint("sh", "-c",
			"while [ ! -f "+startReady+" ]; do sleep 0.1; done; exec sh "+startScript),
		testcontainers.WithAdditionalLifecycleHooks(testcontainers.ContainerLifecycleHooks{
			PostStarts: []testcontainers.ContainerHook{func(ctx context.Context, c testcontainers.Container) error {
				endpoint, err := c.PortEndpoint(ctx, clientPort, "")
				if err != nil {
					return err
				}
				broker = endpoint
				script := fmt.Sprintf("export KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://%s\nexec /etc/kafka/docker/run\n", endpoint)
				if err := c.CopyToContainer(ctx, []byte(script), startScript, 0o755); err != nil {
					return err
				}
				return c.CopyToContainer(ctx, nil, startReady, 0o644)
			}},
		}),
		testcontainers.WithWaitStrategy(wait.ForLog("Kafka Server started").WithStartupTimeout(2*time.Minute)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start kafka: %v", err)
	}
	return []string{broker}
}
