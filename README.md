# BatchSlip — RMC Dispatch & Mix-Design Log

A dispatch-slip and mix-design log for small ready-mix concrete plants. It is part of **Open MSME**, a catalog of free, open-source tools for micro and small businesses in India and the Philippines.

## What it does

- **Approved mix designs, by revision.** Each design records its grade, design basis, cement type, nominal maximum aggregate, target slump and band, any specified maximum w/c ratio and minimum cement content, the generic admixture type, and the kg or L of each material per m3. A change is a new revision with a reason and an approval date, and no revision is ever overwritten. The tool derives the water/cementitious ratio and refuses a design that breaks its own stated limits.
- **A numbered dispatch slip per truck.** Numbers are gap-free. Each slip holds the grade, m3, estimated slump, truck, driver, operator and time of loading. The mix revision in force on the day of loading is resolved automatically and a copy is sealed into the slip, together with the batching tolerances in force. Batched quantities from the panel printout are optional per line; each recorded one is set against its target (per-m3 × m3, to the gram).
- **Corrections and voids, never edits or deletes.** A correction keeps the slip number and needs a reason and a name. A void keeps the number used. Stale screens cannot overwrite each other: a correction must name the version it supersedes.
- **Daily production record** (mixes, customers, tickets and materials used) and **customer-wise m3** over any date range. Both are rebuilt by replaying the log, so a late correction lands on the day the load happened.
- **Audit record.** The book is a SHA-256 hash chain. The check names the first entry that no longer verifies. The batch record and the full log, hashes included, export as CSV.
- **Printable delivery ticket** with the batch record as a plant copy.

## Who it's for

Small RMC plants and site batching operators who now write slips by hand, and the QA person who has to produce batch records for a third-party audit.

## Named rules it implements

| Rule | What the tool does with it | Source (date checked) |
|---|---|---|
| IS 4926:2003 Annex G, delivery ticket information | The ticket layout is the tool's **own working layout** built from this list, G-2 on-site blanks included. It is not a prescribed form. The layout lives in one place: `openTicket` in `web/assets/app.js`. | https://law.resource.org/pub/in/bis/S03/is.4926.2003.pdf (2003 printing, read 2026-12-29) |
| IS 4926:2003 cl. 10.2.1.4, record per load | Each slip holds batched masses, estimated slump, ticket number and time of loading. Missing masses are flagged, never read as zero. | same |
| IS 4926:2003 cl. 10.1.3 and 10.1.5 | Mix designs and their modifications are kept by revision. The daily production record shows customers, mixes, tickets and materials used. | same |
| IS 4926:2003 cl. 13, records kept at least one year | Nothing is deleted. Retention is the operator's job; the tool never prunes. | same |
| IS 4926:2003 Annex E-1(a), batching ±2 % cement and mineral admixtures, ±3 % aggregate, chemical admixture, water | A **fill-in only**, unconfirmed. Loads are judged only after a named person confirms both figures, and the figures are sealed into each slip. **Check current rules**: the standard has one amendment (per the BIS committee list) that was not read. | same; amendment status: https://www.services.bis.gov.in/php/BIS_2.0/bisconnect/pow_new/Pow/download_pow_pdf_dept_commtt/63/190/ (law_check, 2026-12-22) |
| IS 4926:2003 cl. 6.2.1, slump ±25 mm or ±1/3 of the specified value, whichever is less | A button fills a design's slump band with min(25, ⌊target/3⌋). The engineer approves the band. **Check current rules** (amendment not read). | IS 4926 PDF above |
| IS 4926:2003 cl. 4.5.4, admixtures declared on the ticket | A design with a chemical admixture line must name its generic type, which is printed on every ticket. | same |
| IS 10262:2019 (mix proportioning), ACI 211.1 | Recorded as the design basis only. **Not** implemented or checked. | edition per BIS committee list, law_check 2026-12-22 |
| Philippines: ASTM C94 / DPWH specification by contract | No Philippine tolerance figure is shipped. Enter your own and confirm it. ASTM C94 figures could not be confirmed from a free source. | search 2026-12-29: no primary source found |

Not in this tool: cube tests and strength acceptance (IS 456:2000 cl. 16 / Table 11, IS 516 (Part 1/Sec 1):2021) and sampling frequency.

## Install and run

Go 1.25 or later, standard library only:

```sh
go build -o batchslip .
./batchslip                                   # http://127.0.0.1:8080/
./batchslip -addr 127.0.0.1:8137 -data ~/plant-book.json
go test ./...
```

Order of first use: Settings (plant name, slip prefix, tolerances) → Mix designs → Issue a slip.

## Data and privacy

- One JSON file at the `-data` path (default `./batchslip-rmc-dispatch-mix-design-log-data.json`), written atomically with mode `0600`. It holds customer names, sites, truck numbers and operator names. **Who can read it:** your own user account on this computer, an administrator of the computer, and anyone you give a copy or a backup to.
- No outbound network calls. The server answers only to `localhost` or an IP address (this blocks DNS-rebinding pages) and accepts writes only as JSON (this blocks cross-site form posts).
- An empty, cut-off or foreign data file is refused with a message; it is never opened as an empty book. A book whose hash chain is broken still opens, behind a red banner naming the entry.
- Exported file names carry dates only, never customer names.
- It runs on one computer. Other phones and computers do not sync with it.

## Scope and accuracy: what it does not do

- It does not design, proportion or check a mix against IS 10262, ACI 211.1 or any exposure table. The w/c ratio is computed from the quantities as entered (batched water), not the free water after aggregate absorption and moisture.
- It does not read a batching panel. Batched quantities are typed in.
- It holds no prices, invoices or payments. "Customer m3" is m3 dispatched on slips that are not void. Returned or rejected concrete is not held as its own figure: void the slip or correct its quantity.
- The mix revision for a load is chosen by **approval date** (day granularity). A revision approved partway through a day governs that whole day.
- The hash chain shows an edit made to the file by hand. It cannot show an edit by someone who also re-computed every later hash. Write the head hash (shown on the Audit tab and on the printed day record) in a paper register.
- Plant settings (name, prefix, tolerances) are not themselves logged. What matters is sealed into each slip when it is issued.
- Tolerance and slump figures from IS 4926:2003 are from the 2003 printing. Amendment No. 1 was not read.

## Licence

MIT. See `LICENSE`.
