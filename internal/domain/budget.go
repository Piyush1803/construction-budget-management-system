package domain

import (
	"errors"
	"fmt"
)

// Budget change types and statuses, as stored in budget_changes.
const (
	Variation = "variation"
	Transfer  = "transfer"

	Pending  = "pending"
	Approved = "approved"
	Rejected = "rejected"
)

// BudgetChange is a variation (To gains Amount; negative = omission) or a
// transfer (Amount moves From -> To). Heads are identified by any string id.
type BudgetChange struct {
	Type     string
	From, To string
	Amount   Paise
	Status   string
}

// HeadBudget is one cost head's budget build-up (report §2.2):
// RB = OB + approved variations + transfers in − transfers out.
// Pending is the net effect of changes awaiting approval; it is not in RB.
type HeadBudget struct {
	OB, Variations, TransfersIn, TransfersOut, RB, Pending Paise
}

func (h HeadBudget) add(o HeadBudget) HeadBudget {
	return HeadBudget{
		OB: h.OB + o.OB, Variations: h.Variations + o.Variations,
		TransfersIn: h.TransfersIn + o.TransfersIn, TransfersOut: h.TransfersOut + o.TransfersOut,
		RB: h.RB + o.RB, Pending: h.Pending + o.Pending,
	}
}

// RevisedBudget computes each head's budget from its original budget and the
// budget changes. The original budget is never changed; rejected changes are
// ignored.
func RevisedBudget(ob map[string]Paise, changes []BudgetChange) map[string]HeadBudget {
	out := make(map[string]HeadBudget, len(ob))
	for h, v := range ob {
		out[h] = HeadBudget{OB: v}
	}
	upd := func(h string, f func(*HeadBudget)) {
		b := out[h]
		f(&b)
		out[h] = b
	}
	for _, c := range changes {
		switch {
		case c.Status == Approved && c.Type == Variation:
			upd(c.To, func(b *HeadBudget) { b.Variations += c.Amount })
		case c.Status == Approved && c.Type == Transfer:
			upd(c.To, func(b *HeadBudget) { b.TransfersIn += c.Amount })
			upd(c.From, func(b *HeadBudget) { b.TransfersOut += c.Amount })
		case c.Status == Pending && c.Type == Variation:
			upd(c.To, func(b *HeadBudget) { b.Pending += c.Amount })
		case c.Status == Pending && c.Type == Transfer:
			upd(c.To, func(b *HeadBudget) { b.Pending += c.Amount })
			upd(c.From, func(b *HeadBudget) { b.Pending -= c.Amount })
		}
	}
	for h, b := range out {
		b.RB = b.OB + b.Variations + b.TransfersIn - b.TransfersOut
		out[h] = b
	}
	return out
}

// RollUp adds each head's figures into its parent (one level: parent maps a
// head to its parent, "" for a top-level head). Children keep their own.
func RollUp(by map[string]HeadBudget, parent map[string]string) map[string]HeadBudget {
	out := make(map[string]HeadBudget, len(by))
	for h, b := range by {
		out[h] = out[h].add(b)
		if p := parent[h]; p != "" {
			out[p] = out[p].add(b)
		}
	}
	return out
}

// Total sums every head (pass un-rolled figures, or parents count twice).
func Total(by map[string]HeadBudget) HeadBudget {
	var t HeadBudget
	for _, b := range by {
		t = t.add(b)
	}
	return t
}

// CheckChange validates a change against current budgets before it is
// approved: a transfer cannot take more than the source head's revised
// budget, and an omission cannot take a head below zero.
func CheckChange(c BudgetChange, current map[string]HeadBudget) error {
	switch c.Type {
	case Variation:
		if c.Amount == 0 {
			return errors.New("a variation needs a non-zero amount")
		}
		if rb := current[c.To].RB; rb+c.Amount < 0 {
			return fmt.Errorf("this omission would take the head below zero: its revised budget is %s", FormatINR(rb))
		}
	case Transfer:
		if c.Amount <= 0 {
			return errors.New("a transfer needs a positive amount")
		}
		if c.From == c.To {
			return errors.New("a transfer needs two different cost heads")
		}
		if rb := current[c.From].RB; c.Amount > rb {
			return fmt.Errorf("the source head has only %s of revised budget to transfer", FormatINR(rb))
		}
	default:
		return fmt.Errorf("unknown change type %q", c.Type)
	}
	return nil
}
