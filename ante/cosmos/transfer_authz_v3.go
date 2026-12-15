package cosmos

import (
	"fmt"
	sdkvesting "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"
	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/authz"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/cosmos/cosmos-sdk/x/feegrant"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	transfertypes "github.com/cosmos/ibc-go/v11/modules/apps/transfer/types"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// MaxAuthzListEntries is the one list cap QOM applies, from the hardening v3
// activation height, to the list fields of new authz grants and fee
// allowances (QOM-SEC-45 and QOM-SEC-51): ICS-20 TransferAuthorization
// allowed_packet_data per allocation, StakeAuthorization allow/deny list, and
// feegrant AllowedMsgAllowance allowed_messages. Each list must also have no
// duplicate entries; StakeAuthorization entries must be validator operator
// addresses and allowed_messages entries must be non-empty.
const MaxAuthzListEntries = 256

// Optional H3 policy rules (open decisions for the validators). The frozen
// hardening-v3 rule set registers none, so both slices are empty and this
// decorator behaves exactly as without them. Each optional policy patch
// (patches/policy/*.diff) adds one file whose init() appends a check here.
// Tx checks see the top-level msgs; msg checks see every msg, including the
// msgs inside MsgExec (any nesting level). Both run only from H3, in every
// mode, like the list caps. Adopting any policy patch changes the H3 rules:
// the from-genesis post-H3 replay must be redone on the new build.
var (
	qomPolicyTxChecks  []func(msgs []sdk.Msg) error
	qomPolicyMsgChecks []func(msg sdk.Msg) error
)

// MaxTransferAuthzAllowedPacketData bounds allowed_packet_data per allocation
// in a new ICS-20 TransferAuthorization grant.
const MaxTransferAuthzAllowedPacketData = MaxAuthzListEntries

// TransferAuthzLimitDecorator applies the shared list policy (see
// MaxAuthzListEntries) to new grants and fee allowances, top level or inside
// MsgExec. For TransferAuthorization it rejects an allocation with more than
// MaxTransferAuthzAllowedPacketData allowed_packet_data entries or with
// duplicate entries.
//
// QOM hardening v3 (QOM-SEC-45), defence in depth: the memo comparison is
// fixed in ibc-go validateMemo at every height (output identical). This bounds
// the list size as well. Consensus rule, active from the hardening v3
// activation height in every mode (including CheckTx, so the mempool is never
// stricter than the next block). Existing grants are not touched.
type TransferAuthzLimitDecorator struct{}

func NewTransferAuthzLimitDecorator() TransferAuthzLimitDecorator {
	return TransferAuthzLimitDecorator{}
}

func (TransferAuthzLimitDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if pqauthtypes.HardeningV3Active(ctx.BlockHeight()) {
		for _, check := range qomPolicyTxChecks {
			if err := check(tx.GetMsgs()); err != nil {
				return ctx, errorsmod.Wrap(errortypes.ErrInvalidRequest, err.Error())
			}
		}
		if err := checkTransferAuthzGrants(tx.GetMsgs(), 1); err != nil {
			return ctx, errorsmod.Wrap(errortypes.ErrInvalidRequest, err.Error())
		}
	}
	return next(ctx, tx, simulate)
}

func checkTransferAuthzGrants(msgs []sdk.Msg, lvl int) error {
	if lvl >= maxNestedMsgs {
		return fmt.Errorf("found more nested msgs than permitted; got: %d, expected: <%d", lvl, maxNestedMsgs)
	}
	for _, msg := range msgs {
		for _, check := range qomPolicyMsgChecks {
			if err := check(msg); err != nil {
				return err
			}
		}
		switch m := msg.(type) {
		case *authz.MsgExec:
			inner, err := m.GetMessages()
			if err != nil {
				return err
			}
			if err := checkTransferAuthzGrants(inner, lvl+1); err != nil {
				return err
			}
		case *clienttypes.MsgCreateClient, *clienttypes.MsgUpgradeClient:
			// QOM-SEC-54
			if err := checkIBCClientMsg(m); err != nil {
				return errorsmod.Wrap(errortypes.ErrInvalidRequest, err.Error())
			}
		case *sdkvesting.MsgCreatePeriodicVestingAccount:
			// QOM-SEC-53: one list cap for vesting schedules too
			if n := len(m.VestingPeriods); n > MaxAuthzListEntries {
				return errorsmod.Wrapf(errortypes.ErrInvalidRequest, "vesting_periods: %d entries, max %d", n, MaxAuthzListEntries)
			}
		case *feegrant.MsgGrantAllowance:
			// QOM-SEC-51 / RC1: every list inside a fee allowance, at any
			// wrapping depth, is bounded, not only the lists of a top-level
			// AllowedMsgAllowance.
			// (Shared list policy, see MaxAuthzListEntries.)
			a, err := m.GetFeeAllowanceI()
			if err != nil {
				return err
			}
			if err := checkFeeAllowance(a, 1); err != nil {
				return err
			}
		case *authz.MsgGrant:
			a, err := m.GetAuthorization()
			if err != nil {
				return err
			}
			if sa, ok := a.(*banktypes.SendAuthorization); ok {
				// RC1: bank SendAuthorization spend_limit and allow_list.
				if err := checkCoinsField("send authorization spend_limit", sa.SpendLimit); err != nil {
					return err
				}
				if err := checkListField("send authorization allow_list", sa.AllowList, func(e string) error {
					_, err := sdk.AccAddressFromBech32(e)
					return err
				}); err != nil {
					return err
				}
				continue
			}
			if sa, ok := a.(*stakingtypes.StakeAuthorization); ok {
				// QOM-SEC-51: entries must be unique and non-empty, and the
				// list is bounded by the shared list cap.
				for _, list := range []struct {
					name string
					v    *stakingtypes.StakeAuthorization_Validators
				}{{"allow_list", sa.GetAllowList()}, {"deny_list", sa.GetDenyList()}} {
					if list.v == nil {
						continue
					}
					if err := checkListField("stake authorization "+list.name, list.v.Address, func(e string) error {
						_, err := sdk.ValAddressFromBech32(e)
						return err
					}); err != nil {
						return err
					}
				}
				continue
			}
			ta, ok := a.(*transfertypes.TransferAuthorization)
			if !ok {
				continue
			}
			// RC1: allocation count, per-allocation spend_limit and receiver
			// allow_list use the same list policy.
			if n := len(ta.Allocations); n > MaxAuthzListEntries {
				return fmt.Errorf("transfer authorization: %d allocations, max %d", n, MaxAuthzListEntries)
			}
			for i, alloc := range ta.Allocations {
				if err := checkCoinsField(fmt.Sprintf("transfer authorization allocation %d spend_limit", i), alloc.SpendLimit); err != nil {
					return err
				}
				if err := checkListField(fmt.Sprintf("transfer authorization allocation %d allow_list", i), alloc.AllowList, nonEmpty); err != nil {
					return err
				}
				if n := len(alloc.AllowedPacketData); n > MaxTransferAuthzAllowedPacketData {
					return fmt.Errorf("transfer authorization allocation %d: %d allowed_packet_data entries, max %d", i, n, MaxTransferAuthzAllowedPacketData)
				}
				seen := make(map[string]struct{}, len(alloc.AllowedPacketData))
				for _, d := range alloc.AllowedPacketData {
					if _, dup := seen[d]; dup {
						return fmt.Errorf("transfer authorization allocation %d: duplicate allowed_packet_data entry", i)
					}
					seen[d] = struct{}{}
				}
			}
		}
	}
	return nil
}

// checkListField applies the shared list policy: at most MaxAuthzListEntries
// entries, no duplicates, and each entry accepted by valid.
func checkListField(name string, entries []string, valid func(string) error) error {
	if n := len(entries); n > MaxAuthzListEntries {
		return fmt.Errorf("%s: %d entries, max %d", name, n, MaxAuthzListEntries)
	}
	seen := make(map[string]struct{}, len(entries))
	for i, e := range entries {
		if err := valid(e); err != nil {
			return fmt.Errorf("%s entry %d: %w", name, i, err)
		}
		if _, dup := seen[e]; dup {
			return fmt.Errorf("%s: duplicate entry %d", name, i)
		}
		seen[e] = struct{}{}
	}
	return nil
}

// MaxFeeAllowanceDepth bounds how deeply fee allowances may be wrapped
// (AllowedMsgAllowance can wrap any allowance, including another
// AllowedMsgAllowance). Depth 1 is the allowance in the msg itself.
const MaxFeeAllowanceDepth = 4

func nonEmpty(e string) error {
	if e == "" {
		return fmt.Errorf("empty entry")
	}
	return nil
}

// checkCoinsField bounds a coin list (spend limits) by MaxAuthzListEntries.
// Validity, order and duplicates are already enforced by Coins validation in
// the message's ValidateBasic.
func checkCoinsField(name string, coins sdk.Coins) error {
	if n := len(coins); n > MaxAuthzListEntries {
		return fmt.Errorf("%s: %d entries, max %d", name, n, MaxAuthzListEntries)
	}
	return nil
}

// checkFeeAllowance walks a fee allowance and every allowance it wraps
// (review RC1) and applies the shared list policy to each list:
// BasicAllowance spend_limit, PeriodicAllowance basic.spend_limit,
// period_spend_limit and period_can_spend, AllowedMsgAllowance
// allowed_messages (unique, non-empty) and its inner allowance.
func checkFeeAllowance(a feegrant.FeeAllowanceI, depth int) error {
	if depth > MaxFeeAllowanceDepth {
		return fmt.Errorf("fee allowance nested deeper than %d", MaxFeeAllowanceDepth)
	}
	switch al := a.(type) {
	case *feegrant.BasicAllowance:
		return checkCoinsField("basic allowance spend_limit", al.SpendLimit)
	case *feegrant.PeriodicAllowance:
		if err := checkCoinsField("periodic allowance basic.spend_limit", al.Basic.SpendLimit); err != nil {
			return err
		}
		if err := checkCoinsField("periodic allowance period_spend_limit", al.PeriodSpendLimit); err != nil {
			return err
		}
		return checkCoinsField("periodic allowance period_can_spend", al.PeriodCanSpend)
	case *feegrant.AllowedMsgAllowance:
		if err := checkListField("allowed msg allowance allowed_messages", al.AllowedMessages, nonEmpty); err != nil {
			return err
		}
		inner, err := al.GetAllowance()
		if err != nil {
			return err
		}
		return checkFeeAllowance(inner, depth+1)
	default:
		return fmt.Errorf("unsupported fee allowance type %T", a)
	}
}
