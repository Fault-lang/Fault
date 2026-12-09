package runner

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTempSpecB is writeTempSpec adapted for benchmarks.
func writeTempSpecB(b *testing.B, content string) string {
	b.Helper()
	dir := b.TempDir()
	path := filepath.Join(dir, "test.fspec")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		b.Fatalf("could not write temp spec: %v", err)
	}
	return path
}

// copyTestdata copies a file from generator/testdata into a temp dir so the
// runner can resolve relative imports correctly.
func copyTestdata(b *testing.B, relPath string) string {
	b.Helper()
	src := filepath.Join("..", "generator", "testdata", relPath)
	data, err := os.ReadFile(src)
	if err != nil {
		b.Fatalf("could not read testdata %s: %v", relPath, err)
	}
	dir := b.TempDir()
	dst := filepath.Join(dir, filepath.Base(relPath))
	if err := os.WriteFile(dst, data, 0600); err != nil {
		b.Fatalf("could not write testdata copy: %v", err)
	}
	return dst
}

// runTo runs the compiler pipeline up to the given mode and reports any error.
func runTo(b *testing.B, path, mode string) {
	b.Helper()
	r := NewRunner(CompilationConfig{
		Filepath: path,
		Mode:     mode,
		Input:    "fault",
		Output:   "text",
	}, nil)
	result := r.Run()
	if result.Error != nil {
		b.Fatalf("mode=%s: %v", mode, result.Error)
	}
}

// ----------------------------------------------------------------------------
// Fixtures
// ----------------------------------------------------------------------------

// minimal: one stock, one flow, one assert. Smallest meaningful spec.
const minimalSpec = `spec minimal;
def s = stock{
	x: 10.0,
};
def f = flow{
	tank: new s,
	fill: func{
		tank.x <- tank.x + 1.0;
	},
};
run init { t = new f; } { t.fill; };
assert t.tank.x < 20.0;
`

// branching: adds a conditional inside the flow function.
const branchingSpec = `spec branching;
def s = stock{
	value: 30,
};
def f = flow{
	vault: new s,
	fn: func{
		if vault.value > 4 {
			vault.value <- vault.value - 2;
		}
	},
};
run init { l = new f; } {
	l.fn;
	l.fn;
	l.fn;
};
`

// parallel: two flows operating concurrently via | in the run block.
const parallelSpec = `spec parallel;
def tub = stock{
	level: 5,
};
def faucet = flow{
	water: new tub,
	in: func{
		water.level <- 10;
	},
};
def drain = flow{
	water: new tub,
	out: func{
		water.level -> 20;
	},
};
run init { drawn = new faucet; pipe = new drain; } {
	drawn.in | pipe.out;
	drawn.in | pipe.out;
	drawn.in | pipe.out;
	drawn.in | pipe.out;
};
`

// unknowns: free variables + assume/assert, exercises QF_NRA path.
const unknownsSpec = `spec unknowns;
def s = stock{
	a,
	b: 2,
	c: 0,
};
def f = flow{
	data: new s,
	fn: func{
		data.c <- data.a + data.b;
	},
};
assume s.a > 5;
assert s.a <= 6;
run init { loop = new f; } {
	loop.fn;
	loop.fn;
	loop.fn;
};
`

// largeParallel: four flows running concurrently (4! = 24 permutations/step),
// three-variable stock, eight run steps. Stresses parallelPermutations and unroll.
const largeParallelSpec = `spec largeparallel;
def reservoir = stock{
	volume: 100,
	pressure: 50,
	temp: 20,
};
def feeder = flow{
	tank: new reservoir,
	fill: func{
		tank.volume <- tank.volume + 5;
		tank.pressure <- tank.pressure + 1;
	},
};
def drainer = flow{
	tank: new reservoir,
	drain: func{
		tank.volume <- tank.volume - 3;
		tank.pressure <- tank.pressure - 1;
	},
};
def heater = flow{
	tank: new reservoir,
	heat: func{
		tank.temp <- tank.temp + 2;
		tank.pressure <- tank.pressure + 2;
	},
};
def cooler = flow{
	tank: new reservoir,
	cool: func{
		tank.temp <- tank.temp - 1;
		tank.pressure <- tank.pressure - 1;
	},
};
run init {
	f = new feeder;
	d = new drainer;
	h = new heater;
	c = new cooler;
} {
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
	f.fill | d.drain | h.heat | c.cool;
};
assert reservoir.volume > 0;
`

// largeBranching: five-variable stock, two levels of nested conditionals per
// flow func, ten run steps. Stresses SSA cloning and phi-node generation.
const largeBranchingSpec = `spec largebranching;
def plant = stock{
	level: 50,
	rate: 5,
	limit: 80,
	threshold: 20,
	count: 0,
};
def controller = flow{
	s: new plant,
	tick: func{
		if s.level > s.threshold {
			if s.rate > 2 {
				s.level <- s.level - s.rate;
				s.count <- s.count + 1;
			}
			if s.level > s.limit {
				s.rate <- s.rate + 1;
			}
		}
		if s.level < s.threshold {
			if s.count > 3 {
				s.level <- s.level + 10;
				s.rate <- s.rate - 1;
			}
		}
	},
};
run init { ctrl = new controller; } {
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
	ctrl.tick;
};
assert plant.level >= 0;
`

// ----------------------------------------------------------------------------
// Per-stage benchmarks: measure each pipeline stage in isolation.
// Each benchmark stops at the named checkpoint so cost is cumulative up to
// that stage, not just the marginal cost of the stage itself.
// ----------------------------------------------------------------------------

func BenchmarkStage_AST_Minimal(b *testing.B) {
	path := writeTempSpecB(b, minimalSpec)
	for b.Loop() {
		runTo(b, path, "ast")
	}
}

func BenchmarkStage_IR_Minimal(b *testing.B) {
	path := writeTempSpecB(b, minimalSpec)
	for b.Loop() {
		runTo(b, path, "ir")
	}
}

func BenchmarkStage_SMT_Minimal(b *testing.B) {
	path := writeTempSpecB(b, minimalSpec)
	for b.Loop() {
		runTo(b, path, "smt")
	}
}

func BenchmarkStage_AST_Branching(b *testing.B) {
	path := writeTempSpecB(b, branchingSpec)
	for b.Loop() {
		runTo(b, path, "ast")
	}
}

func BenchmarkStage_IR_Branching(b *testing.B) {
	path := writeTempSpecB(b, branchingSpec)
	for b.Loop() {
		runTo(b, path, "ir")
	}
}

func BenchmarkStage_SMT_Branching(b *testing.B) {
	path := writeTempSpecB(b, branchingSpec)
	for b.Loop() {
		runTo(b, path, "smt")
	}
}

func BenchmarkStage_AST_Parallel(b *testing.B) {
	path := writeTempSpecB(b, parallelSpec)
	for b.Loop() {
		runTo(b, path, "ast")
	}
}

func BenchmarkStage_IR_Parallel(b *testing.B) {
	path := writeTempSpecB(b, parallelSpec)
	for b.Loop() {
		runTo(b, path, "ir")
	}
}

func BenchmarkStage_SMT_Parallel(b *testing.B) {
	path := writeTempSpecB(b, parallelSpec)
	for b.Loop() {
		runTo(b, path, "smt")
	}
}

func BenchmarkStage_AST_Unknowns(b *testing.B) {
	path := writeTempSpecB(b, unknownsSpec)
	for b.Loop() {
		runTo(b, path, "ast")
	}
}

func BenchmarkStage_IR_Unknowns(b *testing.B) {
	path := writeTempSpecB(b, unknownsSpec)
	for b.Loop() {
		runTo(b, path, "ir")
	}
}

func BenchmarkStage_SMT_Unknowns(b *testing.B) {
	path := writeTempSpecB(b, unknownsSpec)
	for b.Loop() {
		runTo(b, path, "smt")
	}
}

func BenchmarkStage_AST_LargeParallel(b *testing.B) {
	path := writeTempSpecB(b, largeParallelSpec)
	for b.Loop() {
		runTo(b, path, "ast")
	}
}

func BenchmarkStage_IR_LargeParallel(b *testing.B) {
	path := writeTempSpecB(b, largeParallelSpec)
	for b.Loop() {
		runTo(b, path, "ir")
	}
}

func BenchmarkStage_SMT_LargeParallel(b *testing.B) {
	path := writeTempSpecB(b, largeParallelSpec)
	for b.Loop() {
		runTo(b, path, "smt")
	}
}

func BenchmarkStage_AST_LargeBranching(b *testing.B) {
	path := writeTempSpecB(b, largeBranchingSpec)
	for b.Loop() {
		runTo(b, path, "ast")
	}
}

func BenchmarkStage_IR_LargeBranching(b *testing.B) {
	path := writeTempSpecB(b, largeBranchingSpec)
	for b.Loop() {
		runTo(b, path, "ir")
	}
}

func BenchmarkStage_SMT_LargeBranching(b *testing.B) {
	path := writeTempSpecB(b, largeBranchingSpec)
	for b.Loop() {
		runTo(b, path, "smt")
	}
}
