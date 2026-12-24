package query

// WidenDirectScope returns a copy of q in which has() becomes contains() and
// in() becomes within(), wherever the change can only add results. That holds
// for every occurrence with positive polarity: not negated, not under a
// negation, and not inside a none() quantifier. Occurrences with negative
// polarity are left alone, because widening them would remove results.
//
// The Widening reports which predicates were replaced. q is not modified; the
// copy shares unchanged nodes with it.
//
// The swap always produces a valid query: has/contains and in/within accept
// the same roots and the same arguments.
func WidenDirectScope(q *Query) (*Query, Widening) {
	w := &Widening{}
	out, _ := w.query(q, false)
	return out, *w
}

// Widening records which direct-scope predicates WidenDirectScope replaced.
type Widening struct {
	Has bool // at least one has() became contains()
	In  bool // at least one in() became within()
}

// Changed reports whether any predicate was replaced.
func (w Widening) Changed() bool { return w.Has || w.In }

func (w *Widening) query(q *Query, negated bool) (*Query, bool) {
	if q == nil || q.Predicate == nil {
		return q, false
	}
	pred, changed := w.predicate(q.Predicate, negated)
	if !changed {
		return q, false
	}
	out := *q
	out.Predicate = pred
	return &out, true
}

func (w *Widening) predicate(pred Predicate, negated bool) (Predicate, bool) {
	switch p := pred.(type) {
	case *HasPredicate:
		neg := negated != p.negated
		sub, subChanged := w.query(p.SubQuery, neg)
		if !neg {
			w.Has = true
			return &ContainsPredicate{basePredicate: p.basePredicate, TargetVar: p.TargetVar, SubQuery: sub}, true
		}
		if !subChanged {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *InPredicate:
		neg := negated != p.negated
		sub, subChanged := w.query(p.SubQuery, neg)
		if !neg {
			w.In = true
			return &WithinPredicate{basePredicate: p.basePredicate, Target: p.Target, TargetVar: p.TargetVar, SubQuery: sub}, true
		}
		if !subChanged {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *ContainsPredicate:
		sub, changed := w.query(p.SubQuery, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *WithinPredicate:
		sub, changed := w.query(p.SubQuery, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *RefsPredicate:
		sub, changed := w.query(p.SubQuery, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *RefdPredicate:
		sub, changed := w.query(p.SubQuery, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *AtPredicate:
		sub, changed := w.query(p.SubQuery, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *MembershipPredicate:
		sub, changed := w.query(p.SubQuery, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.SubQuery = sub
		return &out, true
	case *NotPredicate:
		inner, changed := w.predicate(p.Inner, !negated)
		if !changed {
			return p, false
		}
		return &NotPredicate{Inner: inner}, true
	case *OrPredicate:
		preds, changed := w.predicates(p.Predicates, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.Predicates = preds
		return &out, true
	case *GroupPredicate:
		preds, changed := w.predicates(p.Predicates, negated != p.negated)
		if !changed {
			return p, false
		}
		out := *p
		out.Predicates = preds
		return &out, true
	case *ArrayQuantifierPredicate:
		neg := negated != p.negated
		if p.Quantifier == ArrayQuantifierNone {
			neg = !neg
		}
		elem, changed := w.predicate(p.ElementPred, neg)
		if !changed {
			return p, false
		}
		out := *p
		out.ElementPred = elem
		return &out, true
	default:
		return pred, false
	}
}

func (w *Widening) predicates(preds []Predicate, negated bool) ([]Predicate, bool) {
	var out []Predicate
	for i, pred := range preds {
		widened, changed := w.predicate(pred, negated)
		if changed && out == nil {
			out = make([]Predicate, len(preds))
			copy(out, preds)
		}
		if out != nil {
			out[i] = widened
		}
	}
	if out == nil {
		return preds, false
	}
	return out, true
}
