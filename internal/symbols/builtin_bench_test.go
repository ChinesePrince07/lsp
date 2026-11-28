package symbols

import (
	"runtime"
	"testing"
)

func BenchmarkRegisterBuiltins(b *testing.B) {
	b.ReportAllocs()
	var idx *Index
	for i := 0; i < b.N; i++ {
		idx = NewIndex()
		idx.RegisterBuiltins()
	}
	b.StopTimer()
	var before, after runtime.MemStats
	idx = nil
	runtime.GC()
	runtime.ReadMemStats(&before)
	idx = NewIndex()
	idx.RegisterBuiltins()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(idx)
	b.ReportMetric(float64(after.HeapAlloc)-float64(before.HeapAlloc), "retained-B")
}

func BenchmarkLookup(b *testing.B) {
	idx := NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///User.php", "<?php\nnamespace App;\nclass User { public function save() {} }\n")
	names := []string{`App\User`, `App\User::save`, `strlen`, `PHP_EOL`, `ArrayObject`, `E_ALL`, `App\Missing`, `DateTime::format`}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx.Lookup(names[i%len(names)])
	}
}
