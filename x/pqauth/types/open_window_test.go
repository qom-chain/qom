package types_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
)

func TestOpenEVMWindowSignBytes(t *testing.T) {
	addr := bytes.Repeat([]byte{0x11}, 20)
	precompile := bytes.Repeat([]byte{0x04, 0x02}, 10)
	bz, err := types.OpenEVMWindowSignBytes(addr, "qom_99999-1", 7, 99999, precompile)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(bz, []byte(types.OpenEVMWindowDomain)))

	// Walk length-prefixed fields after the domain.
	rest := bz[len(types.OpenEVMWindowDomain):]
	fields := readFields(t, rest)
	require.Equal(t, addr, fields[0])
	require.Equal(t, []byte("qom_99999-1"), fields[1])
	require.Equal(t, uint64BE(7), fields[2])
	require.Equal(t, uint64BE(99999), fields[3])
	require.Equal(t, precompile, fields[4])
	require.Len(t, fields, 5)

	other, err := types.OpenEVMWindowSignBytes(addr, "qom_99999-1", 8, 99999, precompile)
	require.NoError(t, err)
	require.NotEqual(t, bz, other)

	_, err = types.OpenEVMWindowSignBytes(nil, "qom_99999-1", 7, 99999, precompile)
	require.Error(t, err)

	_, err = types.OpenEVMWindowSignBytes(addr, "qom_99999-1", 7, 99999, []byte{0x01})
	require.Error(t, err)
}

func uint64BE(n uint64) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, n)
	return b
}

func readFields(t *testing.T, rest []byte) [][]byte {
	t.Helper()
	var fields [][]byte
	for len(rest) > 0 {
		require.GreaterOrEqual(t, len(rest), 4)
		n := binary.BigEndian.Uint32(rest[:4])
		rest = rest[4:]
		require.GreaterOrEqual(t, uint32(len(rest)), n)
		fields = append(fields, append([]byte(nil), rest[:n]...))
		rest = rest[n:]
	}
	return fields
}
