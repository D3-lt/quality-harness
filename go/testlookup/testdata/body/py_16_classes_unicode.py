"""Mixed search: two classes whose methods hold non-ASCII queries and documents."""

DOCS = [
    "Pain aux graines",
    "Pain de seigle — foncé",
    "パンとバター",
    "Brot und Butter",
]


def score(query, doc):
    return sum(1 for w in query.lower().split() if w in doc.lower())


class TestKeywordSide:
    def test_french_hit(self):
        assert score("pain", DOCS[0]) == 1

    def test_dash_does_not_break(self):
        assert score("foncé", DOCS[1]) == 1

    def test_japanese_hit(self):
        assert score("パン", DOCS[2]) == 1


class TestFusion:
    def test_best_first(self):
        ranked = sorted(DOCS, key=lambda d: -score("pain", d))
        assert ranked[0].startswith(("Pain", "Brot"))

    def test_no_hit_keeps_order(self):
        assert sorted(DOCS, key=lambda d: -score("ø", d)) == DOCS
