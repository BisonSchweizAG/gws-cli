package gcloud

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	workstations "cloud.google.com/go/workstations/apiv1"
	"cloud.google.com/go/workstations/apiv1/workstationspb"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bisonschweizag/gws-cli/internal/log"
	"github.com/bisonschweizag/gws-cli/internal/types"
)

type mockWorkstationsServer struct {
	workstationspb.UnimplementedWorkstationsServer

	getWorkstationFunc       func(ctx context.Context, req *workstationspb.GetWorkstationRequest) (*workstationspb.Workstation, error)
	getWorkstationConfigFunc func(ctx context.Context, req *workstationspb.GetWorkstationConfigRequest) (*workstationspb.WorkstationConfig, error)
}

func (m *mockWorkstationsServer) GetWorkstation(
	ctx context.Context,
	req *workstationspb.GetWorkstationRequest,
) (*workstationspb.Workstation, error) {
	if m.getWorkstationFunc != nil {
		return m.getWorkstationFunc(ctx, req)
	}
	return nil, errors.New("unimplemented")
}

func (m *mockWorkstationsServer) GetWorkstationConfig(
	ctx context.Context,
	req *workstationspb.GetWorkstationConfigRequest,
) (*workstationspb.WorkstationConfig, error) {
	if m.getWorkstationConfigFunc != nil {
		return m.getWorkstationConfigFunc(ctx, req)
	}
	return nil, errors.New("unimplemented")
}

func setupTestClient(t *testing.T, srv workstationspb.WorkstationsServer) (*workstations.Client, func()) {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	s := grpc.NewServer()
	workstationspb.RegisterWorkstationsServer(s, srv)

	go func() {
		_ = s.Serve(lis)
	}()

	conn, err := grpc.NewClient("passthrough://bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("failed to dial bufconn: %v", err)
	}

	client, err := workstations.NewClient(context.Background(), option.WithGRPCConn(conn))
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}

	cleanup := func() {
		_ = client.Close()
		_ = conn.Close()
		s.Stop()
		_ = lis.Close()
	}

	return client, cleanup
}

func Test_waitForWorkstationRunning_TimeoutDoesNotCancelGoogleCall(t *testing.T) {
	prevInterval := pollInterval
	pollInterval = 10 * time.Millisecond
	defer func() { pollInterval = prevInterval }()

	var callCount atomic.Int32
	var ctxCancelledOnCall atomic.Bool

	mockSrv := &mockWorkstationsServer{
		getWorkstationFunc: func(ctx context.Context, req *workstationspb.GetWorkstationRequest) (*workstationspb.Workstation, error) {
			callCount.Add(1)
			if ctx.Err() != nil {
				ctxCancelledOnCall.Store(true)
			}
			return &workstationspb.Workstation{
				Name:  req.GetName(),
				State: workstationspb.Workstation_STATE_STARTING,
			}, nil
		},
	}

	client, cleanup := setupTestClient(t, mockSrv)
	defer cleanup()

	ctx := context.Background()
	ws := &workstationspb.Workstation{
		Name:  "test-workstation",
		State: workstationspb.Workstation_STATE_STARTING,
	}

	timeout := 50 * time.Millisecond
	err := waitForWorkstationRunning(ctx, client, ws, timeout)

	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}

	expectedErr := "timeout waiting for workstation test-workstation to start"
	if err.Error() != expectedErr {
		t.Fatalf("expected error %q, got %q", expectedErr, err.Error())
	}

	// Verify the parent context is not canceled
	if ctx.Err() != nil {
		t.Fatalf("parent context was canceled: %v", ctx.Err())
	}

	// Verify Google calls did not receive a canceled context
	if ctxCancelledOnCall.Load() {
		t.Fatal("Google API call received a canceled context during/after timeout")
	}

	// Verify that polling actually occurred
	if callCount.Load() == 0 {
		t.Fatal("expected at least one GetWorkstation call")
	}
}

func Test_waitForWorkstationRunning_SuccessWhenRunning(t *testing.T) {
	prevInterval := pollInterval
	pollInterval = 10 * time.Millisecond
	defer func() { pollInterval = prevInterval }()

	var callCount atomic.Int32

	mockSrv := &mockWorkstationsServer{
		getWorkstationFunc: func(_ context.Context, req *workstationspb.GetWorkstationRequest) (*workstationspb.Workstation, error) {
			count := callCount.Add(1)
			state := workstationspb.Workstation_STATE_STARTING
			if count >= 3 {
				state = workstationspb.Workstation_STATE_RUNNING
			}
			return &workstationspb.Workstation{
				Name:  req.GetName(),
				State: state,
			}, nil
		},
	}

	client, cleanup := setupTestClient(t, mockSrv)
	defer cleanup()

	ctx := context.Background()
	ws := &workstationspb.Workstation{
		Name:  "test-workstation",
		State: workstationspb.Workstation_STATE_STARTING,
	}

	timeout := 500 * time.Millisecond
	err := waitForWorkstationRunning(ctx, client, ws, timeout)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if ws.GetState() != workstationspb.Workstation_STATE_RUNNING {
		t.Fatalf("expected workstation state RUNNING, got %v", ws.GetState())
	}
}

func Test_waitForWorkstationRunning_ContextCancellation(t *testing.T) {
	prevInterval := pollInterval
	pollInterval = 50 * time.Millisecond
	defer func() { pollInterval = prevInterval }()

	mockSrv := &mockWorkstationsServer{
		getWorkstationFunc: func(_ context.Context, req *workstationspb.GetWorkstationRequest) (*workstationspb.Workstation, error) {
			return &workstationspb.Workstation{
				Name:  req.GetName(),
				State: workstationspb.Workstation_STATE_STARTING,
			}, nil
		},
	}

	client, cleanup := setupTestClient(t, mockSrv)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	ws := &workstationspb.Workstation{
		Name:  "test-workstation",
		State: workstationspb.Workstation_STATE_STARTING,
	}

	// Cancel context quickly
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	err := waitForWorkstationRunning(ctx, client, ws, 5*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func Test_waitForWorkstationRunning_TimeoutErrorLogging(t *testing.T) {
	prevInterval := pollInterval
	pollInterval = 10 * time.Millisecond
	defer func() { pollInterval = prevInterval }()

	mockSrv := &mockWorkstationsServer{
		getWorkstationFunc: func(_ context.Context, req *workstationspb.GetWorkstationRequest) (*workstationspb.Workstation, error) {
			return &workstationspb.Workstation{
				Name:  req.GetName(),
				State: workstationspb.Workstation_STATE_STARTING,
			}, nil
		},
	}

	client, cleanup := setupTestClient(t, mockSrv)
	defer cleanup()

	ctx := context.Background()
	ws := &workstationspb.Workstation{
		Name:  "my-ws",
		State: workstationspb.Workstation_STATE_STARTING,
	}

	timeout := 30 * time.Millisecond
	err := waitForWorkstationRunning(ctx, client, ws, timeout)
	if err == nil {
		t.Fatal("expected timeout error")
	}

	// Capture log when error is logged
	var loggedMessages []string
	log.SetLogger(func(msg string) {
		loggedMessages = append(loggedMessages, msg)
	})
	defer log.SetLogger(log.Stdout)
	loggedMessages = nil

	log.Logf("Error waiting for workstation to start: %v", err)

	expectedMsg := "Error waiting for workstation to start: timeout waiting for workstation my-ws to start"
	if len(loggedMessages) != 1 || loggedMessages[0] != expectedMsg {
		t.Fatalf("expected log message %q, got %v", expectedMsg, loggedMessages)
	}
}

func Test_GetWorkstationStates_ExpectedShutdown(t *testing.T) {
	startTime := timestamppb.New(time.Now().Add(-1 * time.Hour))
	runningTimeoutProto := durationpb.New(2 * time.Hour)
	zeroTimeoutProto := durationpb.New(0)

	tests := []struct {
		name                 string
		state                workstationspb.Workstation_State
		runningTimeout       *durationpb.Duration
		wantExpectedShutdown bool
		wantRunningTimeout   bool
	}{
		{
			name:                 "running with timeout set",
			state:                workstationspb.Workstation_STATE_RUNNING,
			runningTimeout:       runningTimeoutProto,
			wantExpectedShutdown: true,
			wantRunningTimeout:   true,
		},
		{
			name:                 "running with nil timeout",
			state:                workstationspb.Workstation_STATE_RUNNING,
			runningTimeout:       nil,
			wantExpectedShutdown: false,
			wantRunningTimeout:   false,
		},
		{
			name:                 "running with zero timeout",
			state:                workstationspb.Workstation_STATE_RUNNING,
			runningTimeout:       zeroTimeoutProto,
			wantExpectedShutdown: false,
			wantRunningTimeout:   false,
		},
		{
			name:                 "stopped with timeout set",
			state:                workstationspb.Workstation_STATE_STOPPED,
			runningTimeout:       runningTimeoutProto,
			wantExpectedShutdown: false,
			wantRunningTimeout:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockSrv := &mockWorkstationsServer{
				getWorkstationConfigFunc: func(_ context.Context, _ *workstationspb.GetWorkstationConfigRequest) (*workstationspb.WorkstationConfig, error) {
					return &workstationspb.WorkstationConfig{
						RunningTimeout: tt.runningTimeout,
					}, nil
				},
				getWorkstationFunc: func(_ context.Context, _ *workstationspb.GetWorkstationRequest) (*workstationspb.Workstation, error) {
					return &workstationspb.Workstation{
						State:     tt.state,
						StartTime: startTime,
					}, nil
				},
			}

			client, cleanup := setupTestClient(t, mockSrv)
			defer cleanup()

			clientMu.Lock()
			cachedClient = client
			cachedTokenSource = nil
			clientMu.Unlock()
			defer func() {
				clientMu.Lock()
				cachedClient = nil
				cachedTokenSource = nil
				clientMu.Unlock()
			}()

			cfg := &types.Config{
				CurrentContextName: "test-ctx",
				Contexts: map[string]*types.Context{
					"test-ctx": {
						GCloud: &types.GCloud{
							Project: "p",
							Region:  "r",
							Cluster: "c",
							Config:  "cfg",
							Name:    "w",
						},
					},
				},
			}
			_ = cfg.UseContext("test-ctx")

			states, err := GetWorkstationStates(context.Background(), cfg, "")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(states) != 1 {
				t.Fatalf("expected 1 state, got %d", len(states))
			}

			s := states[0]
			if tt.wantRunningTimeout && s.RunningTimeout == nil {
				t.Error("expected RunningTimeout to be set, got nil")
			}
			if !tt.wantRunningTimeout && s.RunningTimeout != nil {
				t.Errorf("expected RunningTimeout to be nil, got %v", *s.RunningTimeout)
			}
			if tt.wantExpectedShutdown && s.ExpectedShutdown == nil {
				t.Error("expected ExpectedShutdown to be set, got nil")
			}
			if !tt.wantExpectedShutdown && s.ExpectedShutdown != nil {
				t.Errorf("expected ExpectedShutdown to be nil, got %v", *s.ExpectedShutdown)
			}
			if tt.wantExpectedShutdown && s.ExpectedShutdown != nil {
				expected := startTime.AsTime().Add(2 * time.Hour)
				if !s.ExpectedShutdown.Equal(expected) {
					t.Errorf("expected shutdown %v, got %v", expected, *s.ExpectedShutdown)
				}
			}
		})
	}
}

func Test_boostConfigIDs(t *testing.T) {
	t.Run("nil config", func(t *testing.T) {
		if got := boostConfigIDs(nil); got != nil {
			t.Fatalf("boostConfigIDs(nil) = %v, want nil", got)
		}
	})

	t.Run("multiple configs", func(t *testing.T) {
		config := &workstationspb.WorkstationConfig{
			Host: &workstationspb.WorkstationConfig_Host{
				Config: &workstationspb.WorkstationConfig_Host_GceInstance_{
					GceInstance: &workstationspb.WorkstationConfig_Host_GceInstance{
						BoostConfigs: []*workstationspb.WorkstationConfig_Host_GceInstance_BoostConfig{
							{Id: "boost-one"},
							{Id: "boost-two"},
						},
					},
				},
			},
		}
		got := boostConfigIDs(config)
		if len(got) != 2 || got[0] != "boost-one" || got[1] != "boost-two" {
			t.Fatalf("boostConfigIDs(config) = %v, want [boost-one boost-two]", got)
		}
	})
}

func Test_matchBoostConfig(t *testing.T) {
	config := &workstationspb.WorkstationConfig{
		Host: &workstationspb.WorkstationConfig_Host{
			Config: &workstationspb.WorkstationConfig_Host_GceInstance_{
				GceInstance: &workstationspb.WorkstationConfig_Host_GceInstance{
					MachineType: "e2-standard-4",
					BoostConfigs: []*workstationspb.WorkstationConfig_Host_GceInstance_BoostConfig{
						{Id: "boost-machine", MachineType: "e2-standard-8"},
						{
							Id:          "boost-gpu",
							MachineType: "e2-standard-4",
							Accelerators: []*workstationspb.WorkstationConfig_Host_GceInstance_Accelerator{
								{Type: "nvidia-tesla-t4", Count: 1},
							},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name         string
		machineType  string
		accelerators map[string]int64
		nilConfig    bool
		want         string
	}{
		{
			name:        "default host",
			machineType: "zones/us-central1-a/machineTypes/e2-standard-4",
		},
		{
			name:        "boost machine type",
			machineType: "zones/us-central1-a/machineTypes/e2-standard-8",
			want:        "boost-machine",
		},
		{
			name:        "accelerator disambiguates boost",
			machineType: "zones/us-central1-a/machineTypes/e2-standard-4",
			accelerators: map[string]int64{
				"nvidia-tesla-t4": 1,
			},
			want: "boost-gpu",
		},
		{
			name:        "nil config",
			machineType: "e2-standard-4",
			nilConfig:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var wsc *workstationspb.WorkstationConfig
			if !tt.nilConfig {
				wsc = config
			}
			if got := matchBoostConfig(tt.machineType, tt.accelerators, wsc); got != tt.want {
				t.Errorf("matchBoostConfig() = %q, want %q", got, tt.want)
			}
		})
	}
}

func Test_ParseWorkstationName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected Workstation
	}{
		{
			name:  "full path",
			input: "projects/my-project/locations/us-central1/workstationClusters/my-cluster/workstationConfigs/my-config/workstations/my-ws",
			expected: Workstation{
				Project: "my-project",
				Region:  "us-central1",
				Cluster: "my-cluster",
				Config:  "my-config",
				Name:    "my-ws",
			},
		},
		{
			name:  "short path",
			input: "a/b/c/d",
			expected: Workstation{
				Project: "",
				Region:  "",
				Cluster: "",
				Config:  "",
				Name:    "",
			},
		},
		{
			name:  "empty",
			input: "",
			expected: Workstation{
				Project: "",
				Region:  "",
				Cluster: "",
				Config:  "",
				Name:    "",
			},
		},
		{
			name:  "extra segments",
			input: "projects/p/locations/r/workstationClusters/c/workstationConfigs/cfg/workstations/w/extra",
			expected: Workstation{
				Project: "p",
				Region:  "r",
				Cluster: "c",
				Config:  "cfg",
				Name:    "w",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseWorkstationName(tt.input)
			if got != tt.expected {
				t.Errorf("ParseWorkstationName() = %+v, want %+v", got, tt.expected)
			}
		})
	}
}

// listMockServer supports mocking the list methods for ListProjectWorkstations tests.
type listMockServer struct {
	workstationspb.UnimplementedWorkstationsServer

	clusters     []*workstationspb.WorkstationCluster
	configs      []*workstationspb.WorkstationConfig
	workstations []*workstationspb.Workstation
}

func (m *listMockServer) ListWorkstationClusters(
	ctx context.Context,
	_ *workstationspb.ListWorkstationClustersRequest,
) (*workstationspb.ListWorkstationClustersResponse, error) {
	_ = ctx
	return &workstationspb.ListWorkstationClustersResponse{
		WorkstationClusters: m.clusters,
	}, nil
}

func (m *listMockServer) ListWorkstationConfigs(
	ctx context.Context,
	_ *workstationspb.ListWorkstationConfigsRequest,
) (*workstationspb.ListWorkstationConfigsResponse, error) {
	_ = ctx
	return &workstationspb.ListWorkstationConfigsResponse{
		WorkstationConfigs: m.configs,
	}, nil
}

func (m *listMockServer) ListWorkstations(
	ctx context.Context,
	_ *workstationspb.ListWorkstationsRequest,
) (*workstationspb.ListWorkstationsResponse, error) {
	_ = ctx
	return &workstationspb.ListWorkstationsResponse{
		Workstations: m.workstations,
	}, nil
}

func Test_ListProjectWorkstations(t *testing.T) {
	startTime := timestamppb.New(time.Now().Add(-1 * time.Hour))
	updateTime := timestamppb.New(time.Now().Add(-30 * time.Minute))

	configName := "projects/test-project/locations/us-central1/workstationClusters/test-cluster/workstationConfigs/test-config"

	mockSrv := &listMockServer{
		configs: []*workstationspb.WorkstationConfig{
			{Name: configName},
		},
		workstations: []*workstationspb.Workstation{
			{
				Name:       configName + "/workstations/ws-1",
				State:      workstationspb.Workstation_STATE_RUNNING,
				StartTime:  startTime,
				UpdateTime: updateTime,
				Env:        map[string]string{wsEnvUserName: "testuser"},
			},
			{
				Name:       configName + "/workstations/ws-2",
				State:      workstationspb.Workstation_STATE_STOPPED,
				UpdateTime: updateTime,
				Env:        map[string]string{wsEnvUserName: "otheruser"},
			},
		},
	}

	client, cleanup := setupTestClient(t, mockSrv)
	defer cleanup()

	clientMu.Lock()
	cachedClient = client
	cachedTokenSource = nil
	clientMu.Unlock()
	defer func() {
		clientMu.Lock()
		cachedClient = nil
		cachedTokenSource = nil
		clientMu.Unlock()
	}()

	cfg := &types.Config{
		CurrentContextName: "test-ctx",
		Contexts: map[string]*types.Context{
			"test-ctx": {
				GCloud: &types.GCloud{
					Project: "test-project",
					Region:  "us-central1",
					Cluster: "test-cluster",
					Config:  "test-config",
					Name:    "ws-1",
				},
			},
		},
	}

	results, err := ListProjectWorkstations(context.Background(), cfg, "test-project", "us-central1", "test-cluster")
	if err != nil {
		t.Fatalf("ListProjectWorkstations() error: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 workstations, got %d", len(results))
	}

	// Check ws-1
	ws1 := results[0]
	if ws1.Name != "ws-1" {
		t.Errorf("ws1 name = %q, want %q", ws1.Name, "ws-1")
	}
	if ws1.Cluster != "test-cluster" {
		t.Errorf("ws1 cluster = %q, want %q", ws1.Cluster, "test-cluster")
	}
	if ws1.Config != "test-config" {
		t.Errorf("ws1 config = %q, want %q", ws1.Config, "test-config")
	}
	if ws1.State != workstationspb.Workstation_STATE_RUNNING {
		t.Errorf("ws1 state = %v, want %v", ws1.State, workstationspb.Workstation_STATE_RUNNING)
	}
	if ws1.LastStarted == nil {
		t.Error("ws1 LastStarted should be set")
	}

	// Check ws-2
	ws2 := results[1]
	if ws2.Name != "ws-2" {
		t.Errorf("ws2 name = %q, want %q", ws2.Name, "ws-2")
	}
	if ws2.State != workstationspb.Workstation_STATE_STOPPED {
		t.Errorf("ws2 state = %v, want %v", ws2.State, workstationspb.Workstation_STATE_STOPPED)
	}
	if ws2.LastStarted != nil {
		t.Error("ws2 LastStarted should be nil (no start time set)")
	}
	if ws1.User != "testuser" {
		t.Errorf("ws1 User = %q, want %q", ws1.User, "testuser")
	}
	if ws2.User != "otheruser" {
		t.Errorf("ws2 User = %q, want %q", ws2.User, "otheruser")
	}
}

func Test_StopWorkstationsForContexts_flag_disabled(t *testing.T) {
	cfg := &types.Config{
		CurrentContextName: "test-ctx",
		Contexts: map[string]*types.Context{
			"test-ctx": {
				StopWorkstationOnExitTunnel: false,
				GCloud: &types.GCloud{
					Project: "test-project",
					Region:  "us-central1",
					Cluster: "test-cluster",
					Config:  "test-config",
					Name:    "ws-1",
				},
			},
		},
	}
	_ = cfg.UseContext("test-ctx")

	// Should return nil without making any API calls when flag is false
	err := StopWorkstationsForContexts(context.Background(), cfg)
	if err != nil {
		t.Errorf("expected nil error when flag is disabled, got: %v", err)
	}
}

func Test_StopWorkstationsForContexts_nil_context(t *testing.T) {
	cfg := &types.Config{
		CurrentContextName: "nonexistent",
		Contexts: map[string]*types.Context{
			"test-ctx": {
				StopWorkstationOnExitTunnel: true,
			},
		},
	}

	// Should return nil when current context is nil
	err := StopWorkstationsForContexts(context.Background(), cfg)
	if err != nil {
		t.Errorf("expected nil error when context is nil, got: %v", err)
	}
}

func Test_ListProjectWorkstations_empty(t *testing.T) {
	mockSrv := &listMockServer{
		configs: []*workstationspb.WorkstationConfig{},
	}

	client, cleanup := setupTestClient(t, mockSrv)
	defer cleanup()

	clientMu.Lock()
	cachedClient = client
	cachedTokenSource = nil
	clientMu.Unlock()
	defer func() {
		clientMu.Lock()
		cachedClient = nil
		cachedTokenSource = nil
		clientMu.Unlock()
	}()

	cfg := &types.Config{
		CurrentContextName: "test-ctx",
		Contexts: map[string]*types.Context{
			"test-ctx": {
				GCloud: &types.GCloud{
					Project: "test-project",
					Region:  "us-central1",
					Cluster: "test-cluster",
					Config:  "test-config",
					Name:    "ws-1",
				},
			},
		},
	}

	results, err := ListProjectWorkstations(context.Background(), cfg, "test-project", "us-central1", "test-cluster")
	if err != nil {
		t.Fatalf("ListProjectWorkstations() error: %v", err)
	}

	if len(results) != 0 {
		t.Errorf("expected 0 workstations, got %d", len(results))
	}
}
