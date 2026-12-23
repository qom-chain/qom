package types

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/cosmos/gogoproto/proto"
	grpc1 "github.com/cosmos/gogoproto/grpc"
	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"google.golang.org/grpc"
)

// QueryRotationEpochRequest queries an account's ML-DSA rotation epoch.
type QueryRotationEpochRequest struct {
	Account string `protobuf:"bytes,1,opt,name=account,proto3" json:"account,omitempty"`
}

func (m *QueryRotationEpochRequest) Reset()         { *m = QueryRotationEpochRequest{} }
func (m *QueryRotationEpochRequest) String() string { return proto.CompactTextString(m) }
func (*QueryRotationEpochRequest) ProtoMessage()    {}
func (m *QueryRotationEpochRequest) XXX_MessageName() string {
	return "cosmos.evm.pqauth.v1.QueryRotationEpochRequest"
}

// QueryRotationEpochResponse is the account rotation epoch. Missing keys are epoch 0.
type QueryRotationEpochResponse struct {
	Epoch uint64 `protobuf:"varint,1,opt,name=epoch,proto3" json:"epoch,omitempty"`
}

func (m *QueryRotationEpochResponse) Reset()         { *m = QueryRotationEpochResponse{} }
func (m *QueryRotationEpochResponse) String() string { return proto.CompactTextString(m) }
func (*QueryRotationEpochResponse) ProtoMessage()    {}

// QueryValidatorRotationEpochRequest queries a validator rotation epoch.
type QueryValidatorRotationEpochRequest struct {
	ConsensusAddress []byte `protobuf:"bytes,1,opt,name=consensus_address,json=consensusAddress,proto3" json:"consensus_address,omitempty"`
}

func (m *QueryValidatorRotationEpochRequest) Reset() { *m = QueryValidatorRotationEpochRequest{} }
func (m *QueryValidatorRotationEpochRequest) String() string {
	return proto.CompactTextString(m)
}
func (*QueryValidatorRotationEpochRequest) ProtoMessage() {}

// QueryValidatorRotationEpochResponse is the validator rotation epoch.
type QueryValidatorRotationEpochResponse struct {
	Epoch uint64 `protobuf:"varint,1,opt,name=epoch,proto3" json:"epoch,omitempty"`
}

func (m *QueryValidatorRotationEpochResponse) Reset() { *m = QueryValidatorRotationEpochResponse{} }
func (m *QueryValidatorRotationEpochResponse) String() string {
	return proto.CompactTextString(m)
}
func (*QueryValidatorRotationEpochResponse) ProtoMessage() {}

func (m *QueryRotationEpochRequest) Marshal() ([]byte, error) {
	return marshalProtoString(1, m.Account), nil
}
func (m *QueryRotationEpochRequest) Unmarshal(bz []byte) error {
	s, err := unmarshalProtoString(bz, 1)
	m.Account = s
	return err
}
func (m *QueryRotationEpochRequest) Size() int { return len(marshalProtoString(1, m.Account)) }

func (m *QueryRotationEpochResponse) Marshal() ([]byte, error) {
	return marshalProtoUint64(1, m.Epoch), nil
}
func (m *QueryRotationEpochResponse) Unmarshal(bz []byte) error {
	v, err := unmarshalProtoUint64(bz, 1)
	m.Epoch = v
	return err
}
func (m *QueryRotationEpochResponse) Size() int { return len(marshalProtoUint64(1, m.Epoch)) }

func (m *QueryValidatorRotationEpochRequest) Marshal() ([]byte, error) {
	return marshalProtoBytes(1, m.ConsensusAddress), nil
}
func (m *QueryValidatorRotationEpochRequest) Unmarshal(bz []byte) error {
	b, err := unmarshalProtoBytes(bz, 1)
	m.ConsensusAddress = b
	return err
}
func (m *QueryValidatorRotationEpochRequest) Size() int {
	return len(marshalProtoBytes(1, m.ConsensusAddress))
}

func (m *QueryValidatorRotationEpochResponse) Marshal() ([]byte, error) {
	return marshalProtoUint64(1, m.Epoch), nil
}
func (m *QueryValidatorRotationEpochResponse) Unmarshal(bz []byte) error {
	v, err := unmarshalProtoUint64(bz, 1)
	m.Epoch = v
	return err
}
func (m *QueryValidatorRotationEpochResponse) Size() int { return len(marshalProtoUint64(1, m.Epoch)) }

// RotationQueryServer is the read-only rotation epoch query service.
type RotationQueryServer interface {
	RotationEpoch(context.Context, *QueryRotationEpochRequest) (*QueryRotationEpochResponse, error)
	ValidatorRotationEpoch(context.Context, *QueryValidatorRotationEpochRequest) (*QueryValidatorRotationEpochResponse, error)
}

// RotationQueryClient queries rotation epochs.
type RotationQueryClient interface {
	RotationEpoch(ctx context.Context, in *QueryRotationEpochRequest, opts ...grpc.CallOption) (*QueryRotationEpochResponse, error)
	ValidatorRotationEpoch(ctx context.Context, in *QueryValidatorRotationEpochRequest, opts ...grpc.CallOption) (*QueryValidatorRotationEpochResponse, error)
}

type rotationQueryClient struct {
	cc grpc.ClientConnInterface
}

func NewRotationQueryClient(cc grpc.ClientConnInterface) RotationQueryClient {
	return &rotationQueryClient{cc}
}

func (c *rotationQueryClient) RotationEpoch(ctx context.Context, in *QueryRotationEpochRequest, opts ...grpc.CallOption) (*QueryRotationEpochResponse, error) {
	out := new(QueryRotationEpochResponse)
	err := c.cc.Invoke(ctx, "/cosmos.evm.pqauth.v1.RotationQuery/RotationEpoch", in, out, opts...)
	return out, err
}

func (c *rotationQueryClient) ValidatorRotationEpoch(ctx context.Context, in *QueryValidatorRotationEpochRequest, opts ...grpc.CallOption) (*QueryValidatorRotationEpochResponse, error) {
	out := new(QueryValidatorRotationEpochResponse)
	err := c.cc.Invoke(ctx, "/cosmos.evm.pqauth.v1.RotationQuery/ValidatorRotationEpoch", in, out, opts...)
	return out, err
}

func RegisterRotationQueryServer(s grpc1.Server, srv RotationQueryServer) {
	s.RegisterService(&rotationQueryServiceDesc, srv)
}

var rotationQueryServiceDesc = grpc.ServiceDesc{
	ServiceName: "cosmos.evm.pqauth.v1.RotationQuery",
	HandlerType: (*RotationQueryServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "RotationEpoch", Handler: rotationEpochHandler},
		{MethodName: "ValidatorRotationEpoch", Handler: validatorRotationEpochHandler},
	},
}

func rotationEpochHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(QueryRotationEpochRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(RotationQueryServer).RotationEpoch(ctx, in)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/cosmos.evm.pqauth.v1.RotationQuery/RotationEpoch"}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(RotationQueryServer).RotationEpoch(ctx, req.(*QueryRotationEpochRequest))
	}
	return interceptor(ctx, in, info, handler)
}

func validatorRotationEpochHandler(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
	in := new(QueryValidatorRotationEpochRequest)
	if err := dec(in); err != nil {
		return nil, err
	}
	if interceptor == nil {
		return srv.(RotationQueryServer).ValidatorRotationEpoch(ctx, in)
	}
	info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/cosmos.evm.pqauth.v1.RotationQuery/ValidatorRotationEpoch"}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		return srv.(RotationQueryServer).ValidatorRotationEpoch(ctx, req.(*QueryValidatorRotationEpochRequest))
	}
	return interceptor(ctx, in, info, handler)
}

// RegisterRotationQueryHTTP exposes the rotation epoch queries over REST.
func RegisterRotationQueryHTTP(mux *runtime.ServeMux, client RotationQueryClient) error {
	patternAccount, err := runtime.NewPattern(1, []int{2, 0, 2, 1, 2, 2, 2, 3, 2, 4, 1, 0, 4, 1, 5, 5}, []string{"cosmos", "evm", "pqauth", "v1", "rotation_epoch", "account"}, "")
	if err != nil {
		return err
	}
	mux.Handle("GET", patternAccount, func(w http.ResponseWriter, req *http.Request, pathParams map[string]string) {
		resp, err := client.RotationEpoch(req.Context(), &QueryRotationEpochRequest{Account: pathParams["account"]})
		if err != nil {
			runtime.HTTPError(req.Context(), mux, &runtime.JSONPb{}, w, req, err)
			return
		}
		forwardJSON(w, map[string]uint64{"epoch": resp.Epoch})
	})
	patternVal, err := runtime.NewPattern(1, []int{2, 0, 2, 1, 2, 2, 2, 3, 2, 4, 1, 0, 4, 1, 5, 5}, []string{"cosmos", "evm", "pqauth", "v1", "validator_rotation_epoch", "consensus_address"}, "")
	if err != nil {
		return err
	}
	mux.Handle("GET", patternVal, func(w http.ResponseWriter, req *http.Request, pathParams map[string]string) {
		raw, err := hex.DecodeString(pathParams["consensus_address"])
		if err != nil {
			raw = []byte(pathParams["consensus_address"])
		}
		resp, err := client.ValidatorRotationEpoch(req.Context(), &QueryValidatorRotationEpochRequest{ConsensusAddress: raw})
		if err != nil {
			runtime.HTTPError(req.Context(), mux, &runtime.JSONPb{}, w, req, err)
			return
		}
		forwardJSON(w, map[string]uint64{"epoch": resp.Epoch})
	})
	return nil
}

func forwardJSON(w http.ResponseWriter, resp any) {
	bz, err := json.Marshal(resp)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(bz)
}

func marshalProtoString(field int, s string) []byte {
	if s == "" {
		return nil
	}
	return marshalProtoBytes(field, []byte(s))
}

func marshalProtoBytes(field int, b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	out := appendVarint(nil, uint64(field<<3|2))
	out = appendVarint(out, uint64(len(b)))
	return append(out, b...)
}

func marshalProtoUint64(field int, v uint64) []byte {
	if v == 0 {
		return nil
	}
	out := appendVarint(nil, uint64(field<<3))
	return appendVarint(out, v)
}

func appendVarint(dst []byte, v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return append(dst, buf[:n]...)
}

func unmarshalProtoString(bz []byte, field int) (string, error) {
	b, err := unmarshalProtoBytes(bz, field)
	return string(b), err
}

func unmarshalProtoBytes(bz []byte, want int) ([]byte, error) {
	for len(bz) > 0 {
		key, n := binary.Uvarint(bz)
		if n <= 0 {
			return nil, io.ErrUnexpectedEOF
		}
		bz = bz[n:]
		field := int(key >> 3)
		wire := int(key & 7)
		switch wire {
		case 2:
			l, n := binary.Uvarint(bz)
			if n <= 0 || int(l) > len(bz)-n {
				return nil, io.ErrUnexpectedEOF
			}
			val := bz[n : n+int(l)]
			bz = bz[n+int(l):]
			if field == want {
				return append([]byte(nil), val...), nil
			}
		case 0:
			_, n := binary.Uvarint(bz)
			if n <= 0 {
				return nil, io.ErrUnexpectedEOF
			}
			bz = bz[n:]
		default:
			return nil, fmt.Errorf("unsupported wire type %d", wire)
		}
	}
	return nil, nil
}

func unmarshalProtoUint64(bz []byte, want int) (uint64, error) {
	for len(bz) > 0 {
		key, n := binary.Uvarint(bz)
		if n <= 0 {
			return 0, io.ErrUnexpectedEOF
		}
		bz = bz[n:]
		field := int(key >> 3)
		wire := int(key & 7)
		if wire != 0 {
			return 0, fmt.Errorf("unsupported wire type %d", wire)
		}
		v, n := binary.Uvarint(bz)
		if n <= 0 {
			return 0, io.ErrUnexpectedEOF
		}
		bz = bz[n:]
		if field == want {
			return v, nil
		}
	}
	return 0, nil
}

