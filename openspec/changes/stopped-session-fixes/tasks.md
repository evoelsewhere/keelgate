# Tasks

Run Go commands from `backend/` with `GOMAXPROCS=4`. The tests of `sessionmanager` run in WSL.

- [ ] 1.1 Clear the mark and record no loop error when nothing was stopped. Verify with a test that fails today, and that a real pause still records the error before the stop
- [ ] 2.1 Report the failed end when no session takes over. Verify both scenarios with tests that fail today, and that a close or a shutdown during the resume still ends the run as before
- [ ] 2.2 Check what `keelgate-agents` does with an end from `idle` after `IdleRun`, and with a message sent between the two. Correct the ADR
- [ ] 3.1 `GOOS=linux` vet and lint, and the tests of the touched packages with `-race`, pass
