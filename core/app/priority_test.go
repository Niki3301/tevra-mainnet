package app

import (
	"fmt"
	"strings"
	"testing"
)

func c(id, from, to string, high bool) candidate { return candidate{[]byte(id), from, to, high} }
func ids(cs []candidate) string {
	var res []string
	for _, v := range scheduleSegment(cs) {
		res = append(res, string(v))
	}
	return strings.Join(res, ",")
}
func TestPriorityFair(t *testing.T) {
	a := []candidate{c("s0", "a", "b", false), c("s1", "c", "d", false), c("h0", "e", "f", true), c("h1", "g", "h", true), c("h2", "i", "j", true), c("h3", "k", "l", true)}
	if g := ids(a); g != "h0,h1,s0,h2,h3,s1" {
		t.Fatal(g)
	}
}
func TestPriorityDependencies(t *testing.T) {
	a := []candidate{c("fund", "a", "b", false), c("spend", "b", "c", true), c("change", "b", "d", false), c("independent", "x", "y", true)}
	if g := ids(a); g != "independent,fund,spend,change" {
		t.Fatal(g)
	}
}
func TestPriorityFlood(t *testing.T) {
	a := []candidate{c("ordinary", "a", "b", false)}
	for i := 0; i < 1000; i++ {
		a = append(a, c(fmt.Sprint(i), fmt.Sprint("s", i), fmt.Sprint("r", i), true))
	}
	order := scheduleSegment(a)
	if string(order[2]) != "ordinary" {
		t.Fatal("ordinary request starved")
	}
	if len(order) != len(a) {
		t.Fatal("lost items")
	}
}
func TestSameSenderSequenceOrder(t *testing.T) {
	a := []candidate{c("0", "a", "b", false), c("1", "a", "c", true), c("2", "a", "d", true)}
	if g := ids(a); g != "0,1,2" {
		t.Fatal(g)
	}
}
