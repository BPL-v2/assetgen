package items

import "math"

// pow returns x**y correctly rounded, like glibc's pow (which numpy uses), for 0 <= x and finite y.
// Go's math.Pow can be off by an ulp, and the original pipeline truncates to uint8 right after
// values like 32/255 make an sRGB round trip, so a single ulp shows up as a different pixel. This
// carries log and exp in double-double arithmetic (~100 bits) and rounds once at the end.
func pow(x, y float64) float64 {
	switch {
	case x == 0:
		if y > 0 {
			return 0
		}
		return math.Pow(x, y)
	case x == 1 || y == 0:
		return 1
	case x < 0 || math.IsInf(x, 0) || math.IsNaN(x) || math.IsInf(y, 0) || math.IsNaN(y):
		return math.Pow(x, y)
	}
	l := ddLog(x)
	return ddExp(ddMulF(l, y))
}

// dd is an unevaluated sum hi + lo with |lo| <= ulp(hi)/2.
type dd struct{ hi, lo float64 }

func twoSum(a, b float64) dd {
	s := a + b
	bb := s - a
	return dd{s, (a - (s - bb)) + (b - bb)}
}

func quickTwoSum(a, b float64) dd {
	s := a + b
	return dd{s, b - (s - a)}
}

func twoProd(a, b float64) dd {
	p := a * b
	return dd{p, math.FMA(a, b, -p)}
}

func ddAdd(a, b dd) dd {
	s := twoSum(a.hi, b.hi)
	t := twoSum(a.lo, b.lo)
	s.lo += t.hi
	s = quickTwoSum(s.hi, s.lo)
	s.lo += t.lo
	return quickTwoSum(s.hi, s.lo)
}

func ddMul(a, b dd) dd {
	p := twoProd(a.hi, b.hi)
	p.lo += a.hi*b.lo + a.lo*b.hi
	return quickTwoSum(p.hi, p.lo)
}

func ddMulF(a dd, b float64) dd {
	p := twoProd(a.hi, b)
	p.lo += a.lo * b
	return quickTwoSum(p.hi, p.lo)
}

func ddDiv(a, b dd) dd {
	q1 := a.hi / b.hi
	r := ddAdd(a, ddMulF(b, -q1))
	q2 := r.hi / b.hi
	r = ddAdd(r, ddMulF(b, -q2))
	q3 := r.hi / b.hi
	q := quickTwoSum(q1, q2)
	return ddAdd(q, dd{q3, 0})
}

var ln2 = dd{0.6931471805599453, 2.3190468138462996e-17}

// ddLog is ln(x) for finite x > 0: x = m*2^e with m in [sqrt(1/2), sqrt(2)), then
// ln m = 2*atanh(s) with s = (m-1)/(m+1).
func ddLog(x float64) dd {
	m, e := math.Frexp(x)
	if m < math.Sqrt2/2 {
		m *= 2
		e--
	}
	s := ddDiv(dd{m - 1, 0}, twoSum(m, 1)) // m-1 is exact for m in [0.5, 2]
	s2 := ddMul(s, s)
	sum, term := s, s
	for k := 3; ; k += 2 {
		term = ddMul(term, s2)
		t := ddDiv(term, dd{float64(k), 0})
		if math.Abs(t.hi) < 1e-36 {
			break
		}
		sum = ddAdd(sum, t)
	}
	return ddAdd(ddMulF(sum, 2), ddMulF(ln2, float64(e)))
}

// ddExp is exp(z) rounded to float64: z = k*ln2 + r, exp(r) from expm1 of r/2^10 by Taylor series,
// squared back up 10 times.
func ddExp(z dd) float64 {
	if z.hi > 709.8 {
		return math.Inf(1)
	}
	if z.hi < -745.2 {
		return 0
	}
	k := math.Round(z.hi / ln2.hi)
	r := ddAdd(z, ddMulF(ln2, -k))
	const squarings = 10
	r = dd{math.Ldexp(r.hi, -squarings), math.Ldexp(r.lo, -squarings)}

	em1, term := r, r // exp(r)-1 = r + r^2/2! + ...
	for n := 2; n < 20; n++ {
		term = ddDiv(ddMul(term, r), dd{float64(n), 0})
		if math.Abs(term.hi) < 1e-36 {
			break
		}
		em1 = ddAdd(em1, term)
	}
	for range squarings { // e^(2r)-1 = (e^r-1)*(e^r+1)
		em1 = ddMul(em1, ddAdd(em1, dd{2, 0}))
	}
	v := ddAdd(em1, dd{1, 0})
	return math.Ldexp(v.hi+v.lo, int(k))
}
