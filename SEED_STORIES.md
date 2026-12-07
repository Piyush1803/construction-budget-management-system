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

Any change to seed data must keep all five stories true. Add a test that asserts them.
