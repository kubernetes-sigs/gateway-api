/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package grpc

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	pb "sigs.k8s.io/gateway-api-conformance-images/echo-basic/grpcechoserver"
	"sigs.k8s.io/gateway-api/conformance/utils/config"
)

// recordingClient is a Client that records whether Close was called and returns
// a canned response, so MakeRequestAndExpectEventuallyConsistentResponse can be
// exercised without a real gRPC server.
type recordingClient struct {
	closed    bool
	sendCalls int
	response  *Response
}

var _ Client = (*recordingClient)(nil)

func (c *recordingClient) SendRPC(_ *testing.T, _ string, _ ExpectedResponse, _ time.Duration) (*Response, error) {
	c.sendCalls++

	return c.response, nil
}

func (c *recordingClient) Close() { c.closed = true }

// TestMakeRequestDoesNotCloseCallerSuppliedClient pins the ownership contract:
// the helper closes only the DefaultClient it constructs when passed nil, never
// a caller-supplied (injected) client, which the caller may reuse afterwards.
func TestMakeRequestDoesNotCloseCallerSuppliedClient(t *testing.T) {
	t.Parallel()

	client := &recordingClient{response: &Response{Code: codes.Unavailable}}

	timeoutConfig := config.TimeoutConfig{
		RequiredConsecutiveSuccesses: 1,
		MaxTimeToConsistency:         5 * time.Second,
	}
	// A non-OK code keeps compareResponse from inspecting the (absent) echo
	// payload; the helper only needs the request to "succeed" once to return.
	expected := ExpectedResponse{
		EchoRequest: &pb.EchoRequest{},
		Response:    Response{Code: codes.Unavailable},
	}

	MakeRequestAndExpectEventuallyConsistentResponse(t, client, timeoutConfig, "192.0.2.1:50051", expected)

	if client.sendCalls == 0 {
		t.Fatal("expected the helper to call SendRPC on the supplied client")
	}
	if client.closed {
		t.Fatal("helper must not Close a caller-supplied client it does not own")
	}
}

// TestMakeRequestExpectingFailureDoesNotCloseCallerSuppliedClient pins the same
// ownership contract for the failure helper.
func TestMakeRequestExpectingFailureDoesNotCloseCallerSuppliedClient(t *testing.T) {
	t.Parallel()

	client := &recordingClient{response: &Response{Code: codes.Unavailable}}

	timeoutConfig := config.TimeoutConfig{
		RequiredConsecutiveSuccesses: 1,
		MaxTimeToConsistency:         5 * time.Second,
	}
	expected := ExpectedResponse{EchoRequest: &pb.EchoRequest{}}

	MakeRequestAndExpectEventuallyConsistentFailure(t, client, timeoutConfig, "192.0.2.1:50051", expected)

	if client.sendCalls == 0 {
		t.Fatal("expected the helper to call SendRPC on the supplied client")
	}
	if client.closed {
		t.Fatal("helper must not Close a caller-supplied client it does not own")
	}
}

// testEchoServer is a minimal in-process GrpcEcho server whose Echo always
// succeeds, used to exercise DefaultClient against a real connection.
type testEchoServer struct {
	pb.UnimplementedGrpcEchoServer
}

func (testEchoServer) Echo(_ context.Context, _ *pb.EchoRequest) (*pb.EchoResponse, error) {
	return &pb.EchoResponse{}, nil
}

// TestDefaultClientConcurrentSendRPC drives a single shared DefaultClient from many
// goroutines. The exported client documents no single-goroutine restriction, so
// ensureConnection must serialize access to the shared connection: without the lock,
// `go test -race` flags a data race on DefaultClient.Conn. Every concurrent request
// against the in-process server must also succeed.
func TestDefaultClientConcurrentSendRPC(t *testing.T) {
	t.Parallel()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	pb.RegisterGrpcEchoServer(srv, testEchoServer{})
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()
	addr := lis.Addr().String()

	c := &DefaultClient{}
	expected := ExpectedResponse{EchoRequest: &pb.EchoRequest{}}

	const n = 50
	start := make(chan struct{})
	results := make(chan codes.Code, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for range n {
		go func() {
			defer wg.Done()
			<-start
			resp, err := c.SendRPC(t, addr, expected, 5*time.Second)
			if err != nil {
				results <- codes.Unknown
				return
			}
			results <- resp.Code
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	for code := range results {
		require.Equal(t, codes.OK, code, "every concurrent SendRPC on a shared client must succeed")
	}
}

// TestDefaultClientReusableAfterClose verifies a DefaultClient can be reused after
// Close: Close must drop the underlying connection so the next SendRPC redials,
// instead of short-circuiting ensureConnection on an already-closed connection.
func TestDefaultClientReusableAfterClose(t *testing.T) {
	t.Parallel()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	pb.RegisterGrpcEchoServer(srv, testEchoServer{})
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()
	addr := lis.Addr().String()

	expected := ExpectedResponse{EchoRequest: &pb.EchoRequest{}}

	c := &DefaultClient{}
	resp, err := c.SendRPC(t, addr, expected, 5*time.Second)
	require.NoError(t, err)
	require.Equal(t, codes.OK, resp.Code, "first request on a fresh client must succeed")

	c.Close()

	resp2, err2 := c.SendRPC(t, addr, expected, 5*time.Second)
	require.NoError(t, err2)
	require.Equal(t, codes.OK, resp2.Code, "a DefaultClient must be reusable after Close")
}

// namedEchoServer is a GrpcEcho server that reports its name as the pod name
// and the :authority header it received.
type namedEchoServer struct {
	pb.UnimplementedGrpcEchoServer

	name string
}

func (s namedEchoServer) Echo(ctx context.Context, _ *pb.EchoRequest) (*pb.EchoResponse, error) {
	assertions := &pb.Assertions{Context: &pb.Context{Pod: s.name}}
	if md, ok := metadata.FromIncomingContext(ctx); ok && len(md.Get(":authority")) > 0 {
		assertions.Authority = md.Get(":authority")[0]
	}
	return &pb.EchoResponse{Assertions: assertions}, nil
}

// startNamedEchoServer starts a namedEchoServer and returns its address.
func startNamedEchoServer(t *testing.T, name string) string {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := grpc.NewServer()
	pb.RegisterGrpcEchoServer(srv, namedEchoServer{name: name})
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return lis.Addr().String()
}

// TestDefaultClientHonorsAddressAndAuthority verifies that a shared DefaultClient
// sends each request to the address and with the :authority header of that request,
// instead of reusing a connection dialed for an earlier one.
func TestDefaultClientHonorsAddressAndAuthority(t *testing.T) {
	t.Parallel()

	addrs := map[string]string{
		"gateway-a": startNamedEchoServer(t, "gateway-a"),
		"gateway-b": startNamedEchoServer(t, "gateway-b"),
	}

	c := &DefaultClient{}
	defer c.Close()

	for _, tc := range []struct{ server, authority string }{
		{server: "gateway-a", authority: "foo.example.com"},
		{server: "gateway-a", authority: "bar.example.com"},
		{server: "gateway-b", authority: "bar.example.com"},
		{server: "gateway-a", authority: "foo.example.com"},
	} {
		resp, err := c.SendRPC(t, addrs[tc.server], ExpectedResponse{
			EchoRequest:     &pb.EchoRequest{},
			RequestMetadata: &RequestMetadata{Authority: tc.authority},
		}, 5*time.Second)
		require.NoError(t, err)
		require.Equal(t, codes.OK, resp.Code)
		require.Equal(t, tc.server, resp.Response.GetAssertions().GetContext().GetPod(), "request reached the wrong address")
		require.Equal(t, tc.authority, resp.Response.GetAssertions().GetAuthority(), "request had the wrong :authority")
	}
}

// TestDefaultClientUsesCallerSuppliedConn verifies that a connection set by the
// caller is used whatever the address of the request is.
func TestDefaultClientUsesCallerSuppliedConn(t *testing.T) {
	t.Parallel()

	conn, err := grpc.NewClient(startNamedEchoServer(t, "supplied"), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)

	c := &DefaultClient{Conn: conn}
	defer c.Close()

	resp, err := c.SendRPC(t, startNamedEchoServer(t, "other"), ExpectedResponse{EchoRequest: &pb.EchoRequest{}}, 5*time.Second)
	require.NoError(t, err)
	require.Equal(t, "supplied", resp.Response.GetAssertions().GetContext().GetPod())
}
