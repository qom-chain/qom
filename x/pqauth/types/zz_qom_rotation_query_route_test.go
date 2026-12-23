package types

import (
	"testing"

	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"github.com/stretchr/testify/require"
)

func TestQOMRotationQueryHTTPRegisters(t *testing.T) {
	mux := runtime.NewServeMux()
	require.NoError(t, RegisterRotationQueryHTTP(mux, nil))
}

func TestQOMRotationQueryProtoRoundTrip(t *testing.T) {
	req := &QueryRotationEpochRequest{Account: "qom1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqnrql8a"}
	bz, err := req.Marshal()
	require.NoError(t, err)
	var got QueryRotationEpochRequest
	require.NoError(t, got.Unmarshal(bz))
	require.Equal(t, req.Account, got.Account)

	resp := &QueryRotationEpochResponse{Epoch: 7}
	bz, err = resp.Marshal()
	require.NoError(t, err)
	var gotResp QueryRotationEpochResponse
	require.NoError(t, gotResp.Unmarshal(bz))
	require.Equal(t, uint64(7), gotResp.Epoch)
}
