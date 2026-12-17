# FF-11: Relevance-measured search

Search ranked by exact token overlap with fixed field weights (name 3,
topic/tags 2, description 1, LaTeX-only 0.5). That misses synonyms,
symbol spellings, and multiword phrasing, and there was no measurement
to say which improvement actually helps. This unit builds the
measurement first, compares six candidate methods on it, and lets a
rule fixed in advance choose the default.

Lexical search matches words and symbols. It does not learn
relationships between formulas, and nothing here claims otherwise. The
graph-context candidate is a counted bonus from the curated derivation
and concept links, spelled out in each hit's explanation.

## Frozen query set

`data/search_queries.tsv` holds 48 search intentions written from the
searcher's side (the formula a student means, in the words they would
type), each with manually adjudicated graded relevance: grade 3 for
the formula meant, 2 for strongly relevant, 1 for related background.
The set splits into 24 development and 24 held-out queries, with four
queries per failure category in each split: exact-name, synonym,
symbol, phrase, concept, and topic-ambiguous. The file was written,
adjudicated, and frozen (SHA-256
`c31b4c0c31fa7a43acca9aae77e6738dd88ab00647329a2935fa28dea3a3ea00`)
before any candidate method was implemented or compared. No candidate
reads the query set, a formula id, or a sheet name while scoring, and
the test suite pins the file hash so the set cannot drift silently.
Relevant means grade 2 or above for MRR and Recall; nDCG@10 uses gain
2^grade - 1.

## Candidates

Every parameter below was fixed before measurement, from standard
practice rather than fitted values.

- `baseline`: the long-standing exact token overlap, unchanged.
- `normalized-symbols`: baseline weights over normalized tokens.
  Mathematical symbols and LaTeX commands become the words a searcher
  types (∫ and `\int` become "integral", ∇ and `\nabla` become
  "nabla", Greek letters keep their names), possessives lose their
  trailing s, and known compounds contribute both forms ("eigenvalue"
  and "eigen value" find each other).
- `stemming-synonyms`: normalized symbols plus a light suffix
  stemmer and curated synonym expansion at half weight. The synonym
  groups are standard textbook terminology for the same concept:
  derivative/differentiate and integral/integrate (Stewart, Calculus),
  injective/one-to-one, surjective/onto, and orthogonal/perpendicular
  (Lay, Linear Algebra; Ross, Discrete Mathematics), expectation and
  association/correlation (standard statistics usage), and similar.
  No group mentions a formula id or a specific query.
- `phrase`: normalized symbols plus a fixed bonus when the whole
  query, then each adjacent bigram, appears contiguously in a field,
  with name matches worth most.
- `bm25`: BM25-style field weighting over plain tokens, with the
  standard Robertson parameters k1 = 1.2 and b = 0.75, the baseline
  field weights, inverse document frequency over the searched
  catalog, term-frequency saturation, and per-field length
  normalization.
- `graph-rerank`: the baseline top 20 reranked with a separate,
  explainable signal: plus 0.5, capped at 2.0, for each curated
  neighbor (derivation prerequisite, derived formula, or conceptual
  prerequisite in the same sheet) that also matched. No new hits are
  introduced, and `--explain` names the neighbors behind each bonus.

## Preregistered selection rule

Fixed before results were read: a candidate becomes the default only
if, on the held-out split, its nDCG@10 beats the baseline by at least
0.02, its MRR and Recall@10 do not drop, and no failure category
loses more than 0.10 nDCG@10 against the baseline. Otherwise the
baseline stays the default and the result is reported plainly.

## Results

Development split, 24 queries:

| Method | MRR | Recall@5 | Recall@10 | nDCG@10 |
| --- | ---: | ---: | ---: | ---: |
| baseline | 0.7872 | 0.7174 | 0.8167 | 0.7336 |
| normalized-symbols | 0.8229 | 0.7694 | 0.8479 | 0.7529 |
| stemming-synonyms | 0.8119 | 0.7417 | 0.8354 | 0.7483 |
| phrase | 0.8438 | 0.7694 | 0.8479 | 0.7661 |
| bm25 | 0.8115 | 0.7319 | 0.8312 | 0.7709 |
| graph-rerank | 0.7778 | 0.7528 | 0.8167 | 0.7396 |

Held-out split, 24 queries:

| Method | MRR | Recall@5 | Recall@10 | nDCG@10 |
| --- | ---: | ---: | ---: | ---: |
| baseline | 0.7629 | 0.6028 | 0.7333 | 0.6647 |
| normalized-symbols | 0.7594 | 0.6236 | 0.7194 | 0.6652 |
| stemming-synonyms | 0.7823 | 0.6306 | 0.7264 | 0.6918 |
| phrase | 0.8160 | 0.6583 | 0.7194 | 0.7018 |
| bm25 | 0.7931 | 0.6972 | 0.7583 | 0.7140 |
| graph-rerank | 0.7536 | 0.5861 | 0.7333 | 0.6761 |

Held-out nDCG@10 by failure category, four queries each:

| Method | exact-name | synonym | symbol | phrase | concept | topic-ambiguous |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| baseline | 0.8142 | 0.3920 | 0.5208 | 0.8155 | 0.6811 | 0.7646 |
| normalized-symbols | 0.8142 | 0.3920 | 0.5480 | 0.8155 | 0.6567 | 0.7646 |
| stemming-synonyms | 0.8142 | 0.5658 | 0.5393 | 0.8155 | 0.6686 | 0.7474 |
| phrase | 0.8142 | 0.4750 | 0.5480 | 0.8248 | 0.7844 | 0.7646 |
| bm25 | 0.8931 | 0.5555 | 0.5033 | 0.8130 | 0.7279 | 0.7911 |
| graph-rerank | 0.8098 | 0.4259 | 0.5050 | 0.8155 | 0.6950 | 0.8055 |

BM25 is the best held-out method and it clears every part of the
preregistered rule: nDCG@10 improves by 0.0493 over the baseline
(0.7140 against 0.6647, above the 0.02 margin), MRR rises from
0.7629 to 0.7931, Recall@10 rises from 0.7333 to 0.7583, and the
largest category loss is symbol at 0.0175 (0.5033 against 0.5208,
inside the 0.10 tolerance). BM25 also leads the development split on
nDCG@10, so the held-out result is not a split-specific fluke.
`bm25` is therefore the default method. The other candidates stay
available through `search --method`, and `search --explain` shows the
matched terms behind each hit, including the graph-context bonus for
`graph-rerank`.

The mechanism behind the win is inverse document frequency: common
words stop dominating concept queries, and rare name words count for
more. That is also why the exact-name category improves most under
BM25 even though it uses plain tokens.

## Failure examples

Worst held-out queries per candidate, with nDCG@10:

- baseline: "antidifferentiation" scores 0.0000 with no hits at all;
  "∇·F" scores 0.0987; "√ variance" scores 0.2975.
- normalized-symbols: "antidifferentiation" still scores 0.0000;
  "∇·F" scores 0.0000 because the word "dot" matches the dot product
  formulas while divergence falls outside the top 10 (the LaTeX
  command `\cdot` is not yet in the normalization table, so the
  catalog side never produces the token "dot" for divergence);
  "slope of the tangent line" scores 0.3016.
- stemming-synonyms: "∇·F" scores 0.0000 for the same `\cdot`
  reason; "perpendicular vectors" scores 0.0801 because the synonym
  expansion to "orthogonal" carries half weight while "vectors"
  matches many names at full weight; "√ variance" scores 0.2842.
  This is the only candidate that answers "antidifferentiation".
- phrase: "antidifferentiation" and "∇·F" score 0.0000; "√ variance"
  scores 0.3187. Phrase bonuses help most where the query is already
  close to a name, which is why its concept category leads.
- bm25: "antidifferentiation" and "∇·F" score 0.0000; "√ variance"
  scores 0.3187. Plain tokens mean symbol and synonym queries get no
  help beyond weighting, which the symbol category shows.
- graph-rerank: "antidifferentiation" and "∇·F" score 0.0000 because
  reranking cannot introduce hits the baseline missed; "differentiate
  a quotient" scores 0.3010. Graph context helps topic-ambiguous
  queries most (0.8055, the best category score in that column) and
  cannot rescue a query with no lexical foothold.

One development failure is shared by every candidate:
"expectation of a random variable" scores 0.0000 under all six
methods. The common words "of", "a", "random", and "variable" match
descriptions across the catalog and push the expected value formula
outside the top 10. BM25's inverse document frequency softens this
pattern in general, which is part of its measured win, but no
candidate removes stopwords.

## Stability and generality checks

Results are identical across sheet and formula ordering permutations
for every method and every frozen query, because ranking sorts by
score, then sheet, then formula id, and every corpus statistic is
order-independent. Renaming every formula id consistently, links
included, leaves every score unchanged, and the synonym, symbol, and
phrase methods find the right formula in a synthetic catalog they
have never seen, so nothing is tuned to fixed test names. The test
suite pins the measured table above, so a catalog or scoring change
that moves relevance fails loudly and prompts a fresh adjudication
instead of silent drift, and it re-derives the default from the
held-out results so the default cannot drift from the measurement.

## Limitations and follow-ups

- Twenty-four held-out queries from one adjudicator is a small
  measurement. The margins are reported as measured, with no
  significance claim.
- BM25 scores depend on the searched catalog, so scores from a
  single-sheet search are not comparable to scores across all sheets.
  Ranking within one search is the measured quantity.
- The symbol category is slightly worse under the new default
  (0.5033 against 0.5208). Symbol-heavy searchers can choose
  `--method normalized-symbols` or `--method stemming-synonyms`.
- A combined method (BM25 weighting over normalized, stemmed,
  synonym-expanded tokens with phrase bonuses) was not a preregistered
  candidate and was not measured. Evaluating it honestly needs a
  fresh held-out query set, as does expanding the LaTeX command table
  (starting with `\cdot`) or adding stopword handling. Those are
  listed follow-ups, not silent changes to this measurement.
- README and dashboard mention of the new default is a listed
  follow-up only.
