"""A small graph of facts: seven test classes, three methods each."""


class Graph:
    def __init__(self):
        self.edges = set()

    def add(self, s, p, o):
        self.edges.add((s, p, o))

    def out(self, s):
        return sorted(o for (a, _, o) in self.edges if a == s)


class TestAdd:
    def test_one(self):
        g = Graph()
        g.add("a", "knows", "b")
        assert g.out("a") == ["b"]

    def test_two(self):
        g = Graph()
        g.add("a", "knows", "b")
        g.add("a", "knows", "c")
        assert g.out("a") == ["b", "c"]

    def test_duplicate(self):
        g = Graph()
        g.add("a", "p", "b")
        g.add("a", "p", "b")
        assert len(g.edges) == 1


class TestOut:
    def test_none(self):
        assert Graph().out("x") == []

    def test_sorted(self):
        g = Graph()
        g.add("a", "p", "z")
        g.add("a", "p", "b")
        assert g.out("a") == ["b", "z"]

    def test_other_subject(self):
        g = Graph()
        g.add("b", "p", "a")
        assert g.out("a") == []


class TestPredicates:
    def test_two_predicates(self):
        g = Graph()
        g.add("a", "p", "b")
        g.add("a", "q", "b")
        assert len(g.edges) == 2

    def test_out_ignores_predicate(self):
        g = Graph()
        g.add("a", "p", "b")
        g.add("a", "q", "c")
        assert g.out("a") == ["b", "c"]

    def test_empty_predicate(self):
        g = Graph()
        g.add("a", "", "b")
        assert g.out("a") == ["b"]


class TestCycles:
    def test_self_loop(self):
        g = Graph()
        g.add("a", "p", "a")
        assert g.out("a") == ["a"]

    def test_two_cycle(self):
        g = Graph()
        g.add("a", "p", "b")
        g.add("b", "p", "a")
        assert g.out("b") == ["a"]

    def test_no_infinite_loop(self):
        assert Graph().out("a") == []


class TestTypes:
    def test_ints(self):
        g = Graph()
        g.add(1, "p", 2)
        assert g.out(1) == [2]

    def test_tuple_edges(self):
        g = Graph()
        g.add("a", "p", "b")
        assert ("a", "p", "b") in g.edges

    def test_set(self):
        assert isinstance(Graph().edges, set)


class TestUnicode:
    def test_names(self):
        g = Graph()
        g.add("Søren", "kennt", "Åsa")
        assert g.out("Søren") == ["Åsa"]

    def test_cjk(self):
        g = Graph()
        g.add("山", "p", "川")
        assert g.out("山") == ["川"]

    def test_format(self):
        n = len(Graph().edges)
        assert f"{n}" == "0"


class TestLarge:
    def test_many(self):
        g = Graph()
        for i in range(100):
            g.add("a", "p", i)
        assert len(g.out("a")) == 100

    def test_many_subjects(self):
        g = Graph()
        for i in range(10):
            g.add(i, "p", "x")
        assert g.out(5) == ["x"]

    def test_clear(self):
        g = Graph()
        g.add("a", "p", "b")
        g.edges.clear()
        assert g.out("a") == []
