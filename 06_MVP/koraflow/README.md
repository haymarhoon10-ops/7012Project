# KoraFlow (Go web app)

The working KoraFlow MVP for Stage 6 user testing. Each tester opens the game link on their own phone.
It replaces the single-file prototype in `../app/index.html` (kept for reference).

Stack: Go standard library (`net/http`, `html/template`), SQLite (pure Go driver, no C compiler needed),
plain CSS and a small script. One binary, one database file.

## What it does
- **Create a game**: venue, pitch price, kick-off, reply deadline, format, and the organizer's BenefitPay number.
- **Share to WhatsApp**: the link shows a preview card with the title, time, players in and price per player.
- **I'm in / Maybe / Can't play**: no sign-up. A player types their name once; a cookie remembers them on that phone.
  Maybes are released automatically at the reply deadline.
- **Pay to lock (manual)**: each player sends one fixed share by BenefitPay and taps "I've sent it".
  The organizer checks BenefitPay and taps Confirm. Only then is the spot locked. KoraFlow never touches money.
- **Waitlist**: when the game is full, new players wait. If someone drops out, the first person waiting moves up,
  and a paid drop-out is listed for a refund once their replacement pays.
- **Short at the deadline**: re-plan to a smaller format (paid players are asked for the top-up) or cancel,
  which lists everyone who must be refunded.
- **Balanced teams** from each player's self-rated level, with a button to share them to the group.
- **Organizer view**: private organizer link, to-dos (payments to confirm, refunds, top-ups), add players who replied in
  the group, close replies, release unpaid players, demo players for a live pitch demo.
- **Venue view** (`/venues`): prepaid bookings, money collected before kick-off, drop-outs refilled, and the commission.
- The game page refreshes itself every few seconds, so everyone sees replies come in.

## Run it on your computer
Install Go 1.24 or newer from https://go.dev/dl/, then in this folder:

    go run .

Open http://localhost:8080. Data is saved in `koraflow.db` next to it.
Run the tests with `go test ./...`.

Settings (environment variables): `PORT` (default 8080), `DB_PATH` (default `koraflow.db`),
`BASE_URL` (optional, for example `https://koraflow.fly.dev`; otherwise worked out from the request).

## Put it online (Fly.io)
1. Install flyctl: https://fly.io/docs/flyctl/install/ and run `fly auth login`.
2. In this folder: `fly launch --no-deploy --copy-config` (pick a unique app name).
3. `fly volumes create koraflow_data --size 1 --region fra`
4. `fly deploy`
The app runs at `https://<app-name>.fly.dev`. The SQLite file lives on the volume, so data survives restarts.

Any host that runs a Docker container with a persistent disk mounted at `/data` works the same way.

## Privacy
Names, replies and the organizer's BenefitPay number are visible to anyone with the game link.
Testers should only use first names. No phone numbers or emails are collected.
