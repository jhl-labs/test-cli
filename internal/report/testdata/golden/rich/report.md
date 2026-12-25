# Test Report

**Status:** ❌ failing &nbsp;·&nbsp; **Tool:** `test-cli v9.9.9-golden` &nbsp;·&nbsp; **Generated:** 2026-03-04 05:06:07 UTC

**Source:** `0123456789ab (dirty)`

**Languages:** go, python

## Summary

| Metric | Value |
|---|---|
| Tests | 33 |
| Passed | 4 |
| Failed | 27 |
| Errors | 1 |
| Skipped | 1 |
| Pass rate | 12.5% |
| Duration | 3.70s |
| Line coverage | 58.3% (7/12) |
| Branch coverage | 57.1% (4/7) |

## Quality assessment

**Score:** 62/100 (grade **D**) &nbsp;·&nbsp; **Risk:** high &nbsp;·&nbsp; **Findings:** 1 critical, 2 high, 3 medium

| Dimension | Score | Weight | Evidence |
|---|---:|---:|---|
| Reliability | 40/100 | 35% | 28 of 31 failed \| piped |
| Coverage | 78/100 | 30% | lines 82.1% |

### Diagnostic findings

| Severity | Rule | Finding | Evidence | Recommendation |
|---|---|---|---|---|
| CRITICAL | `QA-000` | Finding 0 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |
| HIGH | `QA-001` | Finding 1 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |
| MEDIUM | `QA-002` | Finding 2 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |
| CRITICAL | `QA-003` | Finding 3 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |
| HIGH | `QA-004` | Finding 4 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |
| MEDIUM | `QA-005` | Finding 5 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |
| CRITICAL | `QA-006` | Finding 6 \| title | evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence evidence  | fix \`it\` |

## Baseline comparison

**Result:** **regressed** &nbsp;·&nbsp; **Baseline generated:** 2026-03-02 05:06:07 UTC

| Metric | Baseline | Current | Delta |
|---|---:|---:|---:|
| Quality score | 80 | 62 | -18 |
| Tests | 30 | 33 | +3 |
| Failures | 0 | 28 | +28 |
| Line coverage | 90.0% | 82.1% | -7.9 pt |
| Branch coverage | 60.0% | 57.1% | -2.9 pt |
| Duration | 1000 ms | 3700 ms | +2700 ms |

### New failures

- **[go] core › TestErr**: passed → error
- **[go] core › Test\_New**: new → failed

### File coverage regressions

| File | Baseline | Current | Delta |
|---|---:|---:|---:|
| `src/app/core/a.go` | 100.0% | 50.0% | -50.0 pt |

## Changed-code coverage

**Base:** `origin/main` &nbsp;·&nbsp; **Patch coverage:** 62.5% &nbsp;·&nbsp; **Changed production lines:** 60 across 3 files

| File | Changed | Executable | Covered | Patch coverage | Uncovered changed lines | Unmapped |
|---|---:|---:|---:|---:|---|---:|
| `src/app/core/a.go` | 40 | 30 | 15 | 50.0% | L1, L2, L3, L4, L5, L6, L7, L8, L9, L10, L11, L12 … | 0 |
| `src/app/web/c.ts` | 10 | 10 | 8 | 80.0% | L4, L9 … | 2 |
| `src/app/new.go` | 100 | 0 | 0 | no line data | — | 0 |

> Patch coverage includes only changed executable production lines. Files without line-level coverage evidence are reported separately.

## Run history and flakiness

**Window:** 3 runs &nbsp;·&nbsp; **Flaky candidates:** 1

| Metric | First | Current | Delta | Slope / run | Direction |
|---|---:|---:|---:|---:|---|
| Quality score | 80 | 62 | -18 | -9.00 | declining |
| Line coverage | 90.0% | 82.1% | -7.9 pt | -3.95 pt | declining |
| Duration | 1000 ms | 3700 ms | +2700 ms | +1350 ms | slower |
| Tests | 30 | 33 | +3 | +1.50 | growing |
| Failures | 0 | 28 | +28 | +14.00 | rising |

### Run samples

| Generated | Score | Coverage | Tests | Failures | Duration |
|---|---:|---:|---:|---:|---:|
| 2026-03-01 05:06 UTC | 80 | 90.0% | 30 | 0 | 1000 ms |
| 2026-03-04 05:06 UTC | 62 | 82.1% | 33 | 28 | 3700 ms |

### Flaky candidates

| Test | Status history | Observations | Pass / fail | Failure rate |
|---|---|---:|---:|---:|
| `[go] core › TestErr&#96;x` | passed → error → passed | 3 | 2 / 1 | 33.3% |

> Flaky candidates require at least three observations and both passing and failing/error states.

## By language

| Language | Tests | Failed | Skipped | Line coverage |
|---|---|---|---|---|
| go | 30 | 28 | 1 | 50.0% |
| python | 2 | 0 | 0 | 50.0% |
| typescript | 0 | 0 | 0 | 100.0% |
| unknown | 1 | 0 | 0 | 60.0% |

## Failures (28)

- **[go] core › TestErr**
- **[go] core › Test|Pipe\***
  - want \`a\` got &lt;b&gt; second line ééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééééé…
- **[go] core › TestBulk00**
  - bulk failure 0
- **[go] core › TestBulk01**
  - bulk failure 1
- **[go] core › TestBulk02**
  - bulk failure 2
- **[go] core › TestBulk03**
  - bulk failure 3
- **[go] core › TestBulk04**
  - bulk failure 4
- **[go] core › TestBulk05**
  - bulk failure 5
- **[go] core › TestBulk06**
  - bulk failure 6
- **[go] core › TestBulk07**
  - bulk failure 7
- **[go] core › TestBulk08**
  - bulk failure 8
- **[go] core › TestBulk09**
  - bulk failure 9
- **[go] core › TestBulk10**
  - bulk failure 10
- **[go] core › TestBulk11**
  - bulk failure 11
- **[go] core › TestBulk12**
  - bulk failure 12
- **[go] core › TestBulk13**
  - bulk failure 13
- **[go] core › TestBulk14**
  - bulk failure 14
- **[go] core › TestBulk15**
  - bulk failure 15
- **[go] core › TestBulk16**
  - bulk failure 16
- **[go] core › TestBulk17**
  - bulk failure 17
- **[go] core › TestBulk18**
  - bulk failure 18
- **[go] core › TestBulk19**
  - bulk failure 19
- **[go] core › TestBulk20**
  - bulk failure 20
- **[go] core › TestBulk21**
  - bulk failure 21
- **[go] core › TestBulk22**
  - bulk failure 22
- **[go] core › TestBulk23**
  - bulk failure 23
- **[go] core › TestBulk24**
  - bulk failure 24
- **[go] core › TestBulk25**
  - bulk failure 25

## Lowest coverage files

| File | Line coverage |
|---|---|
| `src/app/core/a.go` | 50.0% |
| `src/app/core/util/b.py` | 50.0% |
| `src/app/d.go` | 60.0% |
| `src/app/web/c.ts` | 100.0% |

## Coverage risk hotspots

| File | Risk | Coverage | Uncovered lines |
|---|---|---:|---:|
| `src/app/core/a.go` | high | 50.0% | 2 |
| `src/app/d.go` | medium | 60.0% | 40 |
| `src/app/web/c.ts` | low | 80.0% | 0 |

## Risk hotspots (churn x complexity x coverage gap, last 90d)

| File | Churn | Complexity | Coverage | Risk score |
|---|---:|---:|---:|---:|
| `src/app/core/a.go` | 12 | 30 | 50.0% | 180.00 |
| `src/app/d.go` | 1 | 2 | 95.0% | 0.10 |

## Slow tests (current run)

| Test | Suite | Duration |
|---|---|---:|
| `test\_one` | tests.test\_b | 2200 ms |
| `TestOK` | core | 12 ms |
| `TestZero` | core | 0 ms |

## Static test-code analysis

Source: 4 files / 400 non-empty LOC · Tests: 2 files / 150 non-empty LOC · Test/source ratio: 0.38

| Rule | Location | Signal |
|---|---|---|
| `disabled-test` | `src/app/core/a\_test.go:12` | t.Skip() \| unconditional |
| `hard-wait` | `tests/test\_b.py:7` | time.sleep(5) |

