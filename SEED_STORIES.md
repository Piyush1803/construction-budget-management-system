# Seed stories — the demo narrative

The deterministic `cmd/seed` command (Week 7, fixed random seed) must produce exactly these stories. Every figure is **illustrative**; none is a quotation. Source: research report §3.3.

## Project
**Celertus Demo — Aravali Heights, Sector 8x, Gurugram.** Stilt + 4 residential floors, 16 flats (4 per floor). Plot about 1,000 sqm; built-up area about 3,600 sqm. Construction budget ₹8.00 crore. Areas: Basement/Foundation, Stilt, Floors 1–4, Terrace, External.

## State at about 55% progress, with 6 months of actuals (realistic S-curve)
1. **Superstructure RCC forecast overrun of about ₹14 lakh**, caused by steel rate drift: actual ₹78,000/MT against a ₹72,000/MT budget (BOQ SS-02, 120 MT).
2. **Masonry labour on Floor 3 runs 18% over planned man-days.**
3. **Plastering is under budget.**
4. **Contingency is 40% drawn.**
5. **3 open alerts: 1 critical, 2 warnings.**

### What `make seed` produces (asserted by `TestSeedStories`)
Work done 53.7%; forecast ₹8.10 Cr against ₹8.00 Cr, so ₹9.85 L (1.2%) over.
1. Superstructure RCC forecast ₹2,14,10,000 against ₹2,00,00,000: ₹14.10 L (7.05%) over. Steel ₹78,000/MT against ₹72,000 (SS-02), and concrete ₹9,600/m³ against ₹9,000 (SS-01).
2. Floor 3 masonry (MS-01, BRICK): mason 91 man-days against 77, beldar 143 against 121, both +18.2%.
3. Plastering ₹3.92 L (9.8%) under.
4. Contingency ₹40 L original, ₹24 L revised: T-01 moved ₹6 L to Earthwork and T-02 ₹10 L to Foundation.
5. 3 open alerts: **1 high** (the superstructure forecast), 2 warnings (the Floor 3 labour lines). It is high, not critical: forecast overruns are critical only from 10%, and 7.05% keeps story 1 true (see DECISIONS.md, Week 7). Two high budget-used alerts on Earthwork and Foundation are marked as seen by the PM.

Also present: a pending variation V-01 of ₹3.5 L on External development. Logins are `admin@`, `owner@`, `pm@` and `supervisor@cbms.demo`, with the password from `SEED_PASSWORD`.

## Trades and daily wages (seed values, editable)
Mason ₹1,000 · Carpenter ₹1,000 · Bar bender ₹950 · Electrician ₹1,000 · Plumber ₹1,000 · Painter ₹900 · Helper/Beldar ₹750.

## 10-minute demo script
1. The owner dashboard shows the overrun story.
2. Click Superstructure to see why: steel rate drift.
3. The labour heat-map points to Floor 3 masonry.
4. Import the client's own BOQ Excel live.
5. Add a cost head named the client's way.
6. Enter a bill as a supervisor on a phone.
7. The alert fires.
8. Download the PDF report.

`TestSeedStories` runs steps 1–8 twice in a row on the seeded data. In step 6 the supervisor enters a steel bill: 6 MT at ₹84,000 (₹5,04,000), against SS-02. Superstructure then goes past 10% over, and in step 7 its alert escalates from high to **critical**, with an email. Run `deploy/reset-demo.sh` before a real demo to get the seeded figures back.

Any change to seed data must keep all five stories true. Add a test that asserts them.
