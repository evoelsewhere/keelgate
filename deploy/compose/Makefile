# Backup and restore of an install. README.md (Back up and restore) says what the file holds.

.PHONY: backup restore

backup: ## Write an encrypted backup to backups/, and keep the last 7
	@./backup.sh backup

restore: ## Restore FILE=<backup>. REPLACE=1 replaces the data of this install. LOST_KEYS=1 goes on without the old encryption keys
	@./backup.sh restore "$(FILE)" $(if $(REPLACE),--replace) $(if $(LOST_KEYS),--lost-keys)
