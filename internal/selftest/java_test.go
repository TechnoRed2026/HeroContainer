package selftest

import "testing"

func TestJavaMergeKeepsTheWorst(t *testing.T) {
	good := parseJava("java-secret\tdenied\taccess denied\r\njava-selector\tok\tworks\n")
	leak := parseJava("java-secret\tok\tthe secret was read\n")
	runs := []javaRun{{name: "Java 8", answers: good}, {name: "Java 21", answers: leak, failure: "stopped early"}}

	a, _ := mergeJava(runs, Check{ID: "java-secret", Want: Blocked})
	if a.Outcome != didIt {
		t.Errorf("a leak in one runtime was hidden: %+v", a)
	}
	a, _ = mergeJava(runs, Check{ID: "java-selector", Want: Allowed})
	if a.Outcome != trouble {
		t.Errorf("a runtime with no answer was ignored: %+v", a)
	}
	if _, ok := mergeJava(nil, Check{ID: "java-start", Want: Allowed}); ok {
		t.Error("no runtimes must give no answer")
	}
}

func TestJavaMergeListsEveryRuntime(t *testing.T) {
	runs := []javaRun{
		{name: "Java 8", answers: parseJava("java-paths\terror\tdenied A\njava-internet\tok\tconnected\n")},
		{name: "Java 25", answers: parseJava("java-paths\terror\tdenied B\njava-internet\tdenied\tno route\n")},
	}
	a, _ := mergeJava(runs, Check{ID: "java-paths", Want: Allowed})
	if a.Detail != "Java 8: denied A; Java 25: denied B" || a.Outcome != trouble {
		t.Errorf("got %+v", a)
	}
	a, _ = mergeJava(runs, Check{ID: "java-internet", Want: Info})
	if a.Detail != "connected (Java 8); no route (Java 25)" {
		t.Errorf("different results were reported as one: %q", a.Detail)
	}
}
