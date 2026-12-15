package eip712

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	errorsmod "cosmossdk.io/errors"

	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

type eip712MessagePayload struct {
	payload        gjson.Result
	numPayloadMsgs int
	message        map[string]interface{}
}

const (
	payloadMsgsField = "msgs"
)

// createEIP712MessagePayload generates the EIP-712 message payload
// corresponding to the input data.
func createEIP712MessagePayload(data []byte) (eip712MessagePayload, error) {
	basicPayload, err := unmarshalBytesToJSONObject(data)
	if err != nil {
		return eip712MessagePayload{}, err
	}

	payload, numPayloadMsgs, err := FlattenPayloadMessages(basicPayload)
	if err != nil {
		return eip712MessagePayload{}, errorsmod.Wrap(err, "failed to flatten payload JSON messages")
	}

	message, ok := payload.Value().(map[string]interface{})
	if !ok {
		return eip712MessagePayload{}, errorsmod.Wrap(errortypes.ErrInvalidType, "failed to parse JSON as map")
	}

	messagePayload := eip712MessagePayload{
		payload:        payload,
		numPayloadMsgs: numPayloadMsgs,
		message:        message,
	}

	return messagePayload, nil
}

// unmarshalBytesToJSONObject converts a bytestream into
// a JSON object, then makes sure the JSON is an object.
func unmarshalBytesToJSONObject(data []byte) (gjson.Result, error) {
	if !gjson.ValidBytes(data) {
		return gjson.Result{}, errorsmod.Wrap(errortypes.ErrJSONUnmarshal, "invalid JSON received")
	}

	payload := gjson.ParseBytes(data)

	if !payload.IsObject() {
		return gjson.Result{}, errorsmod.Wrap(errortypes.ErrJSONUnmarshal, "failed to JSON unmarshal data as object")
	}

	return payload, nil
}

// FlattenPayloadMessages flattens the input payload's messages, representing
// them as key-value pairs of "msg{i}": {Msg}, rather than as an array of Msgs.
// We do this to support messages with different schemas.
func FlattenPayloadMessages(payload gjson.Result) (gjson.Result, int, error) {
	msgs, err := getPayloadMessages(payload)
	if err != nil {
		return gjson.Result{}, 0, err
	}

	// QOM hardening v3 (QOM-SEC-35/36, node-local): the upstream loop called
	// sjson.SetRaw and gjson.Parse once per message on the whole growing
	// payload, which scaled poorly with the message count (EIP-712 fallback for
	// eth_secp256k1 DIRECT signatures). This
	// builds the identical output in one pass: the per-message checks run in
	// the same order with the same errors, the first message is appended with
	// sjson exactly as before, and the rest are inserted where successive
	// sjson appends would have put them (just before the closing brace).
	// TestQOMFlattenPayloadMessagesEquivalence checks byte equality with the
	// upstream algorithm.
	// Top-level keys, collected once (payload.Get per message rescans the
	// whole msgs array every time).
	topKeys := make(map[string]struct{})
	payload.ForEach(func(key, _ gjson.Result) bool {
		topKeys[key.String()] = struct{}{}
		return true
	})
	for i, msg := range msgs {
		field := msgFieldForIndex(i)
		if _, exists := topKeys[field]; exists {
			return gjson.Result{}, 0, errorsmod.Wrapf(
				errortypes.ErrInvalidRequest,
				"malformed payload received, did not expect to find key at field %v", field,
			)
		}
		if !msg.IsObject() {
			return gjson.Result{}, 0, errorsmod.Wrapf(errortypes.ErrInvalidRequest, "msg at index %d is not valid JSON: %v", i, msg)
		}
	}

	flattened := payload
	if len(msgs) > 0 {
		first, err := sjson.SetRaw(payload.Raw, msgFieldForIndex(0), msgs[0].Raw)
		if err != nil {
			return gjson.Result{}, 0, err
		}
		if len(msgs) > 1 {
			end := strings.LastIndexByte(first, '}')
			if end < 0 {
				return gjson.Result{}, 0, errorsmod.Wrap(errortypes.ErrJSONUnmarshal, "malformed payload object")
			}
			var b strings.Builder
			size := len(first)
			for i := 1; i < len(msgs); i++ {
				size += len(msgs[i].Raw) + 16
			}
			b.Grow(size)
			b.WriteString(first[:end])
			for i := 1; i < len(msgs); i++ {
				b.WriteString(",\"")
				b.WriteString(msgFieldForIndex(i))
				b.WriteString("\":")
				b.WriteString(msgs[i].Raw)
			}
			b.WriteString(first[end:])
			first = b.String()
		}
		flattened = gjson.Parse(first)
	}

	flattened, err = payloadWithoutMsgsField(flattened)
	if err != nil {
		return gjson.Result{}, 0, err
	}

	return flattened, len(msgs), nil
}

// getPayloadMessages processes and returns the payload messages as a JSON array.
func getPayloadMessages(payload gjson.Result) ([]gjson.Result, error) {
	rawMsgs := payload.Get(payloadMsgsField)

	if !rawMsgs.Exists() {
		return nil, errorsmod.Wrap(errortypes.ErrInvalidRequest, "no messages found in payload, unable to parse")
	}

	if rawMsgs.Type == gjson.Null {
		return []gjson.Result{}, nil
	}

	if !rawMsgs.IsArray() {
		return nil, errorsmod.Wrap(errortypes.ErrInvalidRequest, "expected type array of messages, cannot parse")
	}

	return rawMsgs.Array(), nil
}

// payloadWithNewMessage returns the updated payload object with the message
// set at the field corresponding to index.
func payloadWithNewMessage(payload gjson.Result, msg gjson.Result, index int) (gjson.Result, error) {
	field := msgFieldForIndex(index)

	if payload.Get(field).Exists() {
		return gjson.Result{}, errorsmod.Wrapf(
			errortypes.ErrInvalidRequest,
			"malformed payload received, did not expect to find key at field %v", field,
		)
	}

	if !msg.IsObject() {
		return gjson.Result{}, errorsmod.Wrapf(errortypes.ErrInvalidRequest, "msg at index %d is not valid JSON: %v", index, msg)
	}

	newRaw, err := sjson.SetRaw(payload.Raw, field, msg.Raw)
	if err != nil {
		return gjson.Result{}, err
	}

	return gjson.Parse(newRaw), nil
}

// msgFieldForIndex returns the payload field for a given message post-flattening.
// e.g. msgs[2] becomes 'msg2'
func msgFieldForIndex(i int) string {
	return fmt.Sprintf("msg%d", i)
}

// payloadWithoutMsgsField returns the updated payload without the "msgs" array
// field, which flattening makes obsolete.
func payloadWithoutMsgsField(payload gjson.Result) (gjson.Result, error) {
	newRaw, err := sjson.Delete(payload.Raw, payloadMsgsField)
	if err != nil {
		return gjson.Result{}, err
	}

	return gjson.Parse(newRaw), nil
}
