package types_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
)

func TestQOMRotationPayloadDomains(t *testing.T) {
	addr := bytes.Repeat([]byte{0x11}, 20)
	secp := bytes.Repeat([]byte{0x22}, 33)
	oldPub := bytes.Repeat([]byte{0x33}, types.MLDSA87PubKeySize)
	newPub := bytes.Repeat([]byte{0x44}, types.MLDSA87PubKeySize)

	pre, err := types.RotateSignBytes(addr, "qom_33303-1", secp, oldPub, newPub)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pre, []byte(types.RotateDomain)))
	require.False(t, bytes.Contains(pre, []byte(types.RotateDomainV2)))

	post, err := types.RotateSignBytesAtEpoch(addr, "qom_33303-1", secp, oldPub, newPub, 7)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(post, []byte(types.RotateDomainV2)))
	var epoch [8]byte
	binary.BigEndian.PutUint64(epoch[:], 7)
	require.True(t, bytes.HasSuffix(post, epoch[:]))
	require.NotEqual(t, pre, post)

	pop, err := types.AccountPoPSignBytes(addr, "qom_33303-1", secp, newPub)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(pop, []byte(types.AccountPoPDomain)))

	window, err := types.OpenEVMWindowSignBytes(addr, "qom_33303-1", 1, 33303, addr)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(window, []byte(types.OpenEVMWindowDomain)))
}
