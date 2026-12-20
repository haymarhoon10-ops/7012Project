# KoraFlow MVP

**The MVP is a working web app in Go:** `koraflow/`. Every tester opens the game link on their own phone.
**Live link:** https://7012project-production.up.railway.app

## What it does
- Organizer creates a game (venue, pitch price, kick-off, reply deadline, format) and shares it to WhatsApp, with a preview card.
- Players open the link, type a name (no sign-up) and tap **I'm in**, **Maybe** or **Can't play**. Maybes are released at the deadline.
- **Pay to lock (manual):** each player sends one fixed share by BenefitPay and taps "I've sent it"; the organizer confirms, and the spot locks. KoraFlow never handles money. The organizer can switch pay-to-lock off for a reliable group.
- **Waitlist:** when the game is full, new players wait. If someone drops out, the first person waiting moves up, and a paid drop-out is listed for a refund once the replacement pays.
- **Re-plan** a short game to a smaller format, or cancel and list everyone to refund.
- **Balanced teams** by level. The organizer can set a player's real level; self-rated players are split evenly between the teams.
- **Venue view:** prepaid bookings KoraFlow brought, drop-outs refilled, and the 3% to 5% commission (free trial on by default).

## Files
- `koraflow/`: the app (Go). How to run and deploy: `koraflow/README.md`
- `KoraFlow_MVP_Plan_and_User_Testing.docx`: MVP workbook answers, test plan, and the record sheet for 5 real users
- `KoraFlow_User_Test_Kit.docx` / `.pdf`: printable test script, tasks by role, record sheet and results summary
- `Evidence/App_Screens/`: screenshots of the Go app with demo players
- `Evidence/User_Tests/`: real test evidence (photos, screenshots, notes, with consent)

## Changes made from evidence
- Live cost per head removed: Organizer 1 said groups split the price equally. Each player sees one fixed share.
- Pay-to-lock can be switched off, and the payment step states the refund guarantee: Organizer 1 warned some players may not want to pay in advance.
- Moved from one shared phone to a real link on each player's phone, so the test matches real use in a WhatsApp group.
- Organizer-verified levels, because strangers who join a group often overrate themselves.

- Pre-test fixes (14 Dec 2026), after 5 walkthroughs on the live app before real users:
  - After a paid player drops out, the game no longer says "Fully paid"; it shows "Booked, 1 spot waiting for payment" until the replacement pays.
  - The BenefitPay number is required when pay-to-lock is on, because players otherwise had no number to send money to.
  - Two players can no longer reply with the same name, so the organizer can tell them apart when confirming payments.
  - On cancel, the organizer is no longer told to refund their own share, and the share and add-player buttons are hidden.
  - "Close replies now" is visible in the organizer panel instead of folded away.
  - Venue commission terms can only be changed by an organizer of a game at that venue; everyone else sees them read-only.

## Still to do (checked 20 Dec 2026)
- Re-export `KoraFlow_MVP_Plan_and_User_Testing.pdf` from Word (the .docx now has the test results).
- Make one improvement round from the results (clearer payment status: "sent" vs "paid, spot locked", easy-to-find confirm controls and unpaid reminders, venue list of upcoming bookings with payment status) and add it to "Changes made from evidence" above.
- Confirm the Railway volume is mounted at `/data` (the Docker image sets `DB_PATH=/data/koraflow.db`), so data survives a redeploy.

## User tests (15 to 19 Dec 2026)
- 5 in-person tests: 2 organizers, 1 player, 2 venue representatives. 3 of 5 finished without help, organizers took 1 min 50 s and 2 min 30 s to create and share, 4 of 5 agreed to a live pilot, nobody got stuck.
- Main finding: every tester wanted to be sure payments are real and recorded.
- Full results in Sections 4 and 7 and the completed record sheets (Appendix B) of `KoraFlow_MVP_Plan_and_User_Testing.docx`, and in business plan Section 13 and Appendix I.

## Done on 14 Dec 2026
- AI pre-test: 5 walkthroughs of the live app, results in `Evidence/Pre_Test/KoraFlow_AI_PreTest_Results.pdf` (not user evidence).
- The 6 fixes listed under "Changes made from evidence" deployed and checked on the live site.

## Done on 20 Dec 2026
- `go vet` and `go test` run on GitHub Actions on every push (`.github/workflows/text.yml`); all tests pass.
- `KoraFlow_MVP_Plan_and_User_Testing.docx` rebuilt (the Word source was missing) with Sections 3, 5, 6, 8 and the new Section 9 brought up to date.
