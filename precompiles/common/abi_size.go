package common

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

const abiWordLength = 32

// CheckABIInputSize rejects ABI encodings whose decoded representation would be
// larger than the encoded input. Repeated or overlapping offsets alias the same
// bytes; the decoder materializes each reference, so an unchecked input can
// expand a small call into a very large Go allocation.
//
// In a canonical encoding every charged region is a disjoint slice of input, so
// the charged total cannot exceed len(input).
func CheckABIInputSize(args abi.Arguments, input []byte) error {
	elems := make([]abi.Type, len(args))
	for i, arg := range args {
		elems[i] = arg.Type
	}
	total := 0
	return abiElemsCheckSize(elems, 0, input, &total)
}

func abiWord(input []byte, pos int) (int, error) {
	if pos < 0 || pos+abiWordLength > len(input) {
		return 0, errors.New("abi: input too short for ABI word")
	}
	v := new(big.Int).SetBytes(input[pos : pos+abiWordLength])
	if !v.IsInt64() || v.Int64() > int64(len(input)) {
		return 0, errors.New("abi: ABI word exceeds input length")
	}
	return int(v.Int64()), nil
}

func abiCharge(input []byte, total *int, n int) error {
	if n < 0 || n > len(input)-*total {
		return errors.New("abi: cumulative decoded size exceeds encoded input size")
	}
	*total += n
	return nil
}

func abiHeadSize(t abi.Type) int {
	if t.T == abi.TupleTy && !abiTypeIsDynamic(t) {
		size := 0
		for _, elem := range t.TupleElems {
			size += abiHeadSize(*elem)
		}
		return size
	}
	if t.T == abi.ArrayTy && !abiTypeIsDynamic(t) {
		return abiHeadSize(*t.Elem) * t.Size
	}
	return abiWordLength
}

func abiTypeIsDynamic(t abi.Type) bool {
	switch t.T {
	case abi.StringTy, abi.BytesTy, abi.SliceTy:
		return true
	case abi.ArrayTy:
		return abiTypeIsDynamic(*t.Elem)
	case abi.TupleTy:
		for _, elem := range t.TupleElems {
			if abiTypeIsDynamic(*elem) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func abiElemsCheckSize(elems []abi.Type, start int, input []byte, total *int) error {
	headSize := 0
	for _, elem := range elems {
		headSize += abiHeadSize(elem)
	}
	if err := abiCharge(input, total, headSize); err != nil {
		return err
	}
	fieldStart := start
	for _, elem := range elems {
		if abiTypeIsDynamic(elem) {
			offset, err := abiWord(input, fieldStart)
			if err != nil {
				return err
			}
			if err := abiValueCheckSize(elem, start+offset, input, total); err != nil {
				return err
			}
		} else if elem.T == abi.TupleTy || elem.T == abi.ArrayTy {
			if err := abiValueCheckSize(elem, fieldStart, input, total); err != nil {
				return err
			}
		}
		fieldStart += abiHeadSize(elem)
	}
	return nil
}

func abiArrayCheckSize(elem abi.Type, size, start int, input []byte, total *int) error {
	if size < 0 {
		return errors.New("abi: negative array size")
	}
	elemSize := abiHeadSize(elem)
	if elemSize == 0 {
		elemSize = abiWordLength
	}
	if size > 0 && size > (len(input)-*total)/elemSize {
		return errors.New("abi: array exceeds input length")
	}
	if abiTypeIsDynamic(elem) {
		if err := abiCharge(input, total, size*abiWordLength); err != nil {
			return err
		}
		for i := 0; i < size; i++ {
			offset, err := abiWord(input, start+i*abiWordLength)
			if err != nil {
				return err
			}
			if err := abiValueCheckSize(elem, start+offset, input, total); err != nil {
				return err
			}
		}
		return nil
	}
	if err := abiCharge(input, total, size*elemSize); err != nil {
		return err
	}
	for i := 0; i < size; i++ {
		if err := abiValueCheckSize(elem, start+i*elemSize, input, total); err != nil {
			return err
		}
	}
	return nil
}

func abiValueCheckSize(t abi.Type, start int, input []byte, total *int) error {
	switch t.T {
	case abi.StringTy, abi.BytesTy:
		length, err := abiWord(input, start)
		if err != nil {
			return err
		}
		padded := length
		if rem := length % abiWordLength; rem != 0 {
			padded += abiWordLength - rem
		}
		if start < 0 || start+abiWordLength+padded > len(input) {
			return errors.New("abi: dynamic content exceeds input length")
		}
		return abiCharge(input, total, abiWordLength+padded)
	case abi.SliceTy:
		size, err := abiWord(input, start)
		if err != nil {
			return err
		}
		if err := abiCharge(input, total, abiWordLength); err != nil {
			return err
		}
		return abiArrayCheckSize(*t.Elem, size, start+abiWordLength, input, total)
	case abi.ArrayTy:
		return abiArrayCheckSize(*t.Elem, t.Size, start, input, total)
	case abi.TupleTy:
		elems := make([]abi.Type, len(t.TupleElems))
		for i, elem := range t.TupleElems {
			elems[i] = *elem
		}
		return abiElemsCheckSize(elems, start, input, total)
	default:
		return nil
	}
}
