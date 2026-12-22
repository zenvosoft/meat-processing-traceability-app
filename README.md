# Meat Processing Traceability App

Links every cut of meat to the animals and suppliers it came from, and to the customers it went to. Made for
small and medium slaughterhouses, cutting plants and meat processors that must answer two questions fast:
which animals are in this pack, and who received meat from this animal?

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by an automated run through its
pages, forms and API with test data. It has not been used in production: run it beside your present records
first and compare some lots in both directions.

## Features

- **Deliveries** of live animals with movement document, from suppliers whose approval has not run out.
- **Animals** by ear tag, or as a group from one holding, with countries of birth and rearing. Entered one by
  one or imported from a CSV file.
- **Inspection and slaughter**: result before slaughter, kill number, hot weight, conformation and fat class.
  An animal inside a medicine withdrawal period cannot be slaughtered.
- **Release of the carcass** with cold weight, core temperature and parts cut off by the inspection. A laboratory
  test can be required from an age you set. Without a negative result there is no release.
- **Cutting and processing runs** take in weighed meat and pack new lots. The yield, the waste and the missing
  weight are shown, and more cannot come out than went in.
- **Bought meat** from other plants with the origin on their label.
- **Labels** with born in, reared in, slaughtered in, cut in, use-by date, lot number and a Code 128 barcode.
- **Shipments** by lot with temperature check and delivery note. Lots on hold or past their date cannot leave.
- **Trace** from any code (lot, supplier lot, ear tag, holding, document, run or shipment) back to animals and
  forward to customers with phone numbers and weights. One button puts everything found on hold.
- **Trace exercises** with a clock and a mass balance against the weight counted in the store.
- **Reports** on suppliers, carcass classes, yields, customers and losses, with CSV export.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later. There are no other dependencies.

    go run .

Open http://127.0.0.1:8082. On the first start, the console prints a setup code for creating the
administrator.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8082` | Address to listen on. Use `0.0.0.0:8082` to reach it from other computers |
| `DATA_DIR` | `data` | Folder for the database |
| `TLS_CERT`, `TLS_KEY` | empty | Certificate files for HTTPS |
| `COOKIE_SECURE` | empty | Set to `true` behind an HTTPS proxy |

## Set up

1. Settings: plant name, approval numbers as they appear on the label, classes, highest temperature, age for
   the laboratory test, and whether a cutting run may mix origins.
2. Suppliers with holding or approval number and the day until which they are approved.
3. Products with shelf life and, for minced meat, the most days between slaughter and production.
4. Customers with a phone number that is answered during a recall.
5. Present stock: book it as meat from a supplier of the kind "Meat plant" with the origin on its label.

Each day: book deliveries, inspect, slaughter, release, start a run, weigh meat in and packs out, close the
run, load and dispatch.

## Rules and formulas

- Every lot packed in a run is linked to every lot that went into that run, because the meat is not kept apart.
  Shorter runs give a smaller recall.
- Origin of a lot = all countries and plants of the meat that went in, followed back to the carcasses. If the
  setting for one origin is on, a cutting run refuses meat whose countries of birth, rearing or slaughter differ.
- Dressing % = hot carcass weight ÷ live weight × 100.
- Lost in the chiller % = (hot weight − cut off − cold weight) ÷ hot weight × 100.
- Yield % = packed ÷ (meat + other ingredients) × 100. Missing = in − packed − waste. More missing weight than
  the tolerance needs a remark.
- Balance of a lot: made − used in runs − loaded − destroyed or corrected = in stock.
- Accounted for in an exercise = (used + loaded + destroyed or corrected + counted) ÷ made × 100, for the lots
  that match the code.
- Age for the laboratory test in completed months on the day of slaughter. Cattle without a birth date count as
  old enough for the test.
- Goods returned by a customer are recorded as destroyed and never go back into stock.

The settings are examples, not legal advice. Temperatures, test ages, limits for minced meat, group sizes and
label wording are set by law. In the European Union, start with Regulation (EC) No 1760/2000 on beef labelling,
Regulation (EC) No 853/2004 on hygiene and Article 18 of Regulation (EC) No 178/2002 on traceability. In other
countries, ask your food authority. Enter the values that apply to you today.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Dashboard | `/dashboard` | Viewer |
| Trace | `/trace` | Viewer |
| Deliveries | `/deliveries` | Viewer |
| Animals | `/animals` | Viewer |
| Cutting and processing | `/runs` | Viewer |
| Lots in stock | `/lots` | Viewer |
| Shipments | `/shipments` | Viewer |
| Trace exercises | `/exercises` | Viewer |
| Suppliers | `/suppliers` | Viewer |
| Customers | `/customers` | Viewer |
| Products | `/products` | Viewer |
| Reports | `/reports` | Viewer |
| Settings | `/settings` | Quality manager |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
| --- | --- |
| Viewer | Read everything and trace |
| Line operator | Also book deliveries and animals, record slaughter, run cutting and processing, book bought meat, ship, manage customers and put things on hold |
| Quality manager | Also inspect, record tests, release or condemn carcasses, lift holds, hold everything a trace found, count and destroy stock, open runs again, undo dispatches, run exercises, manage suppliers, products and settings |
| Administrator | Also manage users, API tokens, the audit trail and backups |

## API

An administrator creates tokens under "API tokens". The first call is for a scale behind the slaughter line, the
second for a scale at the packing table.

    curl -X POST http://127.0.0.1:8082/api/v1/carcasses -H "Authorization: Bearer TOKEN" \
      -d '{"tag":"IE0003","hot_kg":360,"conformation":"U","fat":"4"}'

    curl -X POST http://127.0.0.1:8082/api/v1/outputs -H "Authorization: Bearer TOKEN" \
      -d '{"run":"R-00004","product":"LOIN","kg":85.5,"packs":3,"reference":"SC-1"}'

    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8082/api/v1/trace?code=IE0003"
    curl -H "Authorization: Bearer TOKEN" http://127.0.0.1:8082/api/v1/lots/L261222-0013

A new weighing answers 201. The same weight for the same animal, or the same `reference`, answers 200 and books
nothing. A refused request answers 422 with an `error` text. In a lot, `free` tells whether it may be used or
shipped today.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/trace` | Viewer |
| GET | `/api/v1/lots/{number}` | Viewer |
| POST | `/api/v1/carcasses` | Line operator |
| POST | `/api/v1/outputs` | Line operator |
<!-- /endpoints -->

## Limits

- No connection to scales, ear tag readers or label printers was tested with real devices. The API is there for
  scales, and labels are printed from the browser.
- The barcode holds only the lot number. It is not a GS1-128 code, and it was checked by calculation, not with a
  scanner.
- No connection to national animal databases. Movement documents and passports are entered by hand.
- The trace covers this plant only: one step back to the supplier and one step forward to the customer.
- Carcasses are followed by weight, not by single quarter. The part of the carcass is a note on the line.
- Salt, spices and casings are a text with a weight, not lots with their own stock.
- Inspections are recorded here, not carried out. The software does not replace the official veterinarian or a
  hygiene plan.
- No prices, invoices or payments to farmers.
- All times are those of the computer that runs the application.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->
