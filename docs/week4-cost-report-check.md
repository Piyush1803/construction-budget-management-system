# Week 4 check: the cost report against a hand calculation

The test `TestCostReportMatchesHandCalculation` (`internal/web/costs_test.go`) enters the data below through the app's own forms. It then checks every figure on the Cost report page against this sheet, to the paisa. The scenario is a cut-down version of the seed project in report §3.3, using its sample BOQ lines. All figures are illustrative.

The project budget is **GST-exclusive**, so actual cost = the taxable value of each bill. TDS, retention and other deductions change what is paid, not what the work cost.

## Inputs

**BOQ and original budget**

| Head | Item | Qty | Rate ₹ | Budget ₹ |
|---|---|---|---|---|
| EW Earthwork | EW-01 | 2,400 cum | 300 | 7,20,000 |
| SS Superstructure › SSC | SS-01 | 1,150 cum | 9,000 | 1,03,50,000 |
| SS Superstructure › SST | SS-02 | 120 MT | 72,000 | 86,40,000 |
| MS Masonry | MS-01 | 650 cum | 7,000 | 45,50,000 |
| PL Plastering | PL-01 | 14,000 sqm | 280 | 39,20,000 |
| CT Contingency | CT-01 | 1 LS | 10,00,000 | 10,00,000 |
| **Total** | | | | **2,91,80,000** |

**Budget changes:**
- Transfer CT → MS: ₹4,00,000, approved.
- Variation on EW: +₹1,00,000, approved.
- Variation on SST: +₹5,00,000, still pending, so it is **not** in the revised budget.

**Commitments**

| Order | Item / head | Value ₹ | Status |
|---|---|---|---|
| PO-ST-1 | SS-02 | 93,60,000 | open |
| WO-RCC-1 | SS-01 | 1,03,50,000 | open |
| LC-MS-1 | MS-01 | 20,00,000 | open |
| PO-PL-1 | PL | 5,00,000 | cancelled, so it does not count |
| WO-EW-1 | EW-01 | 7,50,000 | closed, so nothing remains to be billed |

**Bills (taxable value)**

| Bill | Against | ₹ |
|---|---|---|
| EW RA 1 | WO-EW-1 | 7,40,000 |
| Steel ST/101 | PO-ST-1 | 23,40,000 (30 MT at 78,000) |
| Steel ST/102 | PO-ST-1 | 28,08,000 (36 MT at 78,000) |
| RCC RA 1 | WO-RCC-1 | 54,00,000 |
| Shuttering hire | SSC, no item | 1,20,000 |
| Masonry labour RA 1 | LC-MS-1 | 8,00,000 |
| Bricks BR-9 | MS-01, no order | 10,00,000 |
| Plaster PL-1 | PL-01, no order | 3,00,000 |

**Measured quantity done:**
- EW-01: 2,400
- SS-02: 30 + 36 = 66
- SS-01: 600
- MS-01: 300
- PL-01: 1,000
- CT-01: 0

## Rules (report §2.2)

- **Not billed** = for each *open* order, the order value minus what is billed against it, never below 0.
- **Quantity forecast**, for an item with at least 10% of its quantity measured and some cost booked:
  - cost per unit = actual ÷ qty done
  - item ETC = max((BOQ qty − qty done) × cost per unit, not billed on the item)
- **Rest of the head**: everything not covered by a quantity-forecast item gets max(budget left − actual left, not billed left, 0).
- **Head totals:**
  - ETC = sum of the item ETCs + the rest of the head, unless the PM set the ETC by hand.
  - EAC = actual + ETC.
  - VAC = RB − EAC (negative means an overrun).
- **Consumed** = (actual + not billed) ÷ RB.
- **Progress** = Σ(item budget × min(1, done ÷ qty)) ÷ Σ item budget.

## Working

**EW**
- RB = 7,20,000 + 1,00,000 = **8,20,000**. Committed **7,50,000**, because a closed order still counts. Actual **7,40,000**. Not billed **0**, because the order is closed.
- EW-01 is 100% done, so its ETC = max(0 × …, 0) = 0.
- Rest of the head: budget 8,20,000 − 7,20,000 = 1,00,000, with nothing spent on it, so 1,00,000.
- ETC **1,00,000**. EAC **8,40,000**. VAC **−20,000**.
- Consumed 7,40,000 ÷ 8,20,000 = **90.2%**. Progress **100.0%**.

**SSC**
- RB **1,03,50,000**. Committed **1,03,50,000**. Actual 54,00,000 + 1,20,000 = **55,20,000**. Not billed 1,03,50,000 − 54,00,000 = **49,50,000**.
- SS-01 is 600/1,150 done. Cost per unit 54,00,000 ÷ 600 = 9,000. Item ETC = max(550 × 9,000, 49,50,000) = 49,50,000.
- Rest of the head: budget 0, actual 1,20,000 (shuttering), so max(−1,20,000, 0) = 0.
- ETC **49,50,000**. EAC **1,04,70,000**. VAC **−1,20,000**.
- Consumed 1,04,70,000 ÷ 1,03,50,000 = **101.2%**. Progress 600 ÷ 1,150 = **52.2%**.

**SST**
- RB **86,40,000**; the pending variation is excluded. Committed **93,60,000**. Actual **51,48,000**. Not billed **42,12,000**.
- SS-02 is 66/120 done. Cost per unit 51,48,000 ÷ 66 = 78,000, which is 8.3% above the 72,000 budget rate. Item ETC = max(54 × 78,000, 42,12,000) = 42,12,000.
- ETC **42,12,000**. EAC **93,60,000**. VAC **−7,20,000**: the rate-drift overrun.
- Consumed 93,60,000 ÷ 86,40,000 = **108.3%**. Progress 66 ÷ 120 = **55.0%**.

**SS (the sum of SSC and SST)**
- OB and RB **1,89,90,000**. Committed **1,97,10,000**. Actual **1,06,68,000**. Not billed **91,62,000**.
- ETC **91,62,000**. EAC **1,98,30,000**. VAC **−8,40,000**.
- Consumed 1,98,30,000 ÷ 1,89,90,000 = **104.4%**. Progress (54,00,000 + 47,52,000) ÷ 1,89,90,000 = **53.5%**.

**MS**
- RB 45,50,000 + 4,00,000 = **49,50,000**. Committed **20,00,000**. Actual 8,00,000 + 10,00,000 = **18,00,000**. Not billed **12,00,000**.
- MS-01 is 300/650 done. Cost per unit 18,00,000 ÷ 300 = 6,000. Item ETC = max(350 × 6,000, 12,00,000) = 21,00,000.
- Rest of the head: the transferred 4,00,000, with nothing spent, so 4,00,000.
- ETC **25,00,000**. EAC **43,00,000**. VAC **+6,50,000**.
- Consumed 30,00,000 ÷ 49,50,000 = **60.6%**. Progress 300 ÷ 650 = **46.2%**.

**PL**
- RB **39,20,000**. Committed **0**, because the order is cancelled. Actual **3,00,000**. Not billed **0**.
- PL-01 is only 7.1% done, below the 10% threshold, so the whole head is forecast from its budget: ETC = 39,20,000 − 3,00,000 = 36,20,000. The test checks this first.
- The PM then sets the ETC by hand to **33,00,000**. EAC **36,00,000**. VAC **+3,20,000**.
- Consumed 3,00,000 ÷ 39,20,000 = **7.7%**. Progress 1,000 ÷ 14,000 = **7.1%**.

**CT**
- OB **10,00,000**. RB 10,00,000 − 4,00,000 = **6,00,000**. Nothing is spent or committed.
- ETC **6,00,000**. EAC **6,00,000**. VAC **0**.

## Expected report

| Head | OB | RB | Committed | Actual | Not billed | ETC | EAC | VAC | Consumed | Progress |
|---|---|---|---|---|---|---|---|---|---|---|
| EW | 7,20,000 | 8,20,000 | 7,50,000 | 7,40,000 | 0 | 1,00,000 | 8,40,000 | −20,000 | 90.2% | 100.0% |
| SS | 1,89,90,000 | 1,89,90,000 | 1,97,10,000 | 1,06,68,000 | 91,62,000 | 91,62,000 | 1,98,30,000 | −8,40,000 | 104.4% | 53.5% |
| › SSC | 1,03,50,000 | 1,03,50,000 | 1,03,50,000 | 55,20,000 | 49,50,000 | 49,50,000 | 1,04,70,000 | −1,20,000 | 101.2% | 52.2% |
| › SST | 86,40,000 | 86,40,000 | 93,60,000 | 51,48,000 | 42,12,000 | 42,12,000 | 93,60,000 | −7,20,000 | 108.3% | 55.0% |
| MS | 45,50,000 | 49,50,000 | 20,00,000 | 18,00,000 | 12,00,000 | 25,00,000 | 43,00,000 | 6,50,000 | 60.6% | 46.2% |
| PL | 39,20,000 | 39,20,000 | 0 | 3,00,000 | 0 | 33,00,000 | 36,00,000 | 3,20,000 | 7.7% | 7.1% |
| CT | 10,00,000 | 6,00,000 | 0 | 0 | 0 | 6,00,000 | 6,00,000 | 0 | 0.0% | 0.0% |
| **Total** | **2,91,80,000** | **2,92,80,000** | **2,24,60,000** | **1,35,08,000** | **1,03,62,000** | **1,56,62,000** | **2,91,70,000** | **1,10,000** | **81.5%** | **45.4%** |

Cross-checks:
- The heads' VACs sum to the total: −20,000 − 1,20,000 − 7,20,000 + 6,50,000 + 3,20,000 + 0 = 1,10,000 = 2,92,80,000 − 2,91,70,000.
- RB total = OB total + the approved variation of 1,00,000; the transfer moves budget without changing the total.
