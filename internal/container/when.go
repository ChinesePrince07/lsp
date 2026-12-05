package container

import "slices"

type when struct {
	in    [][]string
	notIn []string
}

var never = when{in: [][]string{nil}}

func onlyIn(envs ...string) when {
	return when{in: [][]string{envs}}
}

func notIn(envs ...string) when {
	return when{notIn: envs}
}

func (w when) always() bool {
	return len(w.in) == 0 && len(w.notIn) == 0
}

func (w when) and(other when) when {
	return when{in: slices.Concat(w.in, other.in), notIn: slices.Concat(w.notIn, other.notIn)}
}

func (w when) holds(env string) bool {
	if w.always() {
		return true
	}
	if env == "" {
		return false
	}
	for _, envs := range w.in {
		if !slices.Contains(envs, env) {
			return false
		}
	}
	return !slices.Contains(w.notIn, env)
}
