package benchmark

import (
	"slices"
	"testing"
)

func TestGoTestArgs(t *testing.T) {
	tests := []struct {
		quick, memory, verbose bool
		iterations             string
		want                   []string
	}{
		{want: []string{"test", "-bench=.", "./benchmarks"}},
		{iterations: "1x", want: []string{"test", "-bench=.", "-benchtime=1x", "./benchmarks"}},
		{quick: true, memory: true, verbose: true, iterations: "3x",
			want: []string{"test", "-bench=BenchmarkQuick", "-benchmem", "-benchtime=3x", "-v", "./benchmarks"}},
	}
	for _, tt := range tests {
		if got := goTestArgs(tt.quick, tt.memory, tt.verbose, tt.iterations); !slices.Equal(got, tt.want) {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}
