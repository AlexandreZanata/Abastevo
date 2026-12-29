package tax

import "math/big"

// Term is one named integer in its own scale.
type Term struct {
	Name  string
	Value int64
}

// Step reproduces one derived integer. A sum adds signed Terms. Otherwise
// multiply Terms, divide by the product of Divisors and round once.
type Step struct {
	Line     int // One-based. Zero belongs to the document.
	Field    string
	Sum      bool
	Terms    []Term
	Divisors []Term
	Rounding Rounding
	Basis    string
	Result   int64
}

// Replay recalculates the step from its recorded terms alone.
func (s Step) Replay() (int64, error) {
	if s.Sum {
		total := new(big.Int)
		for _, term := range s.Terms {
			total.Add(total, big.NewInt(term.Value))
		}
		if !total.IsInt64() {
			return 0, refuse(OutOfRange, s.Field)
		}
		return total.Int64(), nil
	}
	numerator, denominator := big.NewInt(1), big.NewInt(1)
	for _, term := range s.Terms {
		numerator.Mul(numerator, big.NewInt(term.Value))
	}
	for _, term := range s.Divisors {
		denominator.Mul(denominator, big.NewInt(term.Value))
	}
	return divide(numerator, denominator, s.Rounding)
}

// tracer records steps and keeps the first refusal.
type tracer struct {
	rounding Rounding
	line     int
	steps    []Step
	err      error
}

func (t *tracer) run(step Step, limit int64, negative Code) int64 {
	if t.err != nil {
		return 0
	}
	step.Line = t.line
	result, err := step.Replay()
	if err != nil {
		if refusal, ok := err.(*Refusal); ok {
			err = refuse(refusal.Code, step.Field)
		}
		t.err = err
		return 0
	}
	if result < 0 {
		t.err = refuse(negative, step.Field)
		return 0
	}
	if result > limit {
		t.err = refuse(OutOfRange, step.Field)
		return 0
	}
	step.Result = result
	t.steps = append(t.steps, step)
	return result
}

func (t *tracer) sum(field, basis string, negative Code, terms ...Term) Money {
	return Money(t.run(Step{Field: field, Sum: true, Terms: terms, Basis: basis}, int64(MaxMoney), negative))
}

func (t *tracer) percent(field, basis string, base Money, rate Rate) Money {
	return Money(t.run(Step{Field: field, Terms: []Term{{"base", int64(base)}, {"rate", int64(rate)}},
		Divisors: []Term{{"whole", int64(Whole)}}, Rounding: t.rounding, Basis: basis}, int64(MaxMoney), InvalidInput))
}

// scale multiplies a rate by a fraction and refuses a lost decimal.
func (t *tracer) scale(field, basis string, rate Rate, numerator, denominator int64) Rate {
	return Rate(t.run(Step{Field: field, Terms: []Term{{"rate", int64(rate)}, {"numerator", numerator}},
		Divisors: []Term{{"denominator", denominator}}, Rounding: exact, Basis: basis}, int64(Whole), InvalidInput))
}
