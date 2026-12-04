package faults

const (
	phraseNext = "Nothing else is needed if the next backup works; you get a mail only if it fails again."
	phraseFwd  = "Forward this email to support."
)

var catalog = []Fault{
	// Source folder
	{
		Code: CodeSRC01, Title: "Source folder not found", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The backup could not find {source} on the server, so the {target} did not run for {fy}.",
		Risk:  "Your backup copy is safe and unchanged: nothing was copied or deleted. Work saved after {last_good} is not protected until this is fixed.",
		Steps: []string{"Check on the server that {source} opens in File Explorer. If a drive is disconnected, reconnect it; if the folder was renamed or moved, put it back.", "Then press Run now on the dashboard or wait for the next backup. If you cannot find the folder, forward this email to support."},
		Vars:  []string{"source", "target", "fy", "last_good"},
	},
	{
		Code: CodeSRC02, Title: "Source folder cannot be read", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport, WhoIT},
		What:  "The backup program is not allowed to open {source}. Someone may have changed the folder's permissions.",
		Risk:  "Your backup copy is safe and unchanged: nothing was copied or deleted. Work saved after {last_good} is not protected until this is fixed.",
		Steps: []string{phraseFwd + " Support checks that the backup account can still read the folder.", "Do not change the folder's permissions yourself."},
		Vars:  []string{"source", "last_good"},
	},
	{
		Code: CodeSRC03, Title: "Source looks empty but the backup has files", Kind: KindAction, Status: "BLOCKED g1", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou},
		What:  "{source} has no files, but the {target} still holds {count} files of {fy}. We stopped the backup so an empty or unplugged folder cannot wipe your backup copy.",
		Risk:  "No. Nothing was deleted from the backup. Your files of {fy} are still in the {target}.",
		Steps: []string{"Check on the server whether your files are in {source}. If a drive is missing or the files were moved by mistake, put them back; the next backup then continues by itself.", `Only if this folder was emptied or moved on purpose: open the dashboard and click "Retire this folder (keep the backup)". If unsure, call support.`},
		Vars:  []string{"source", "target", "count", "fy"},
	},
	{
		Code: CodeSRC04, Title: "Financial-year folder could not be created", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "The backup tried to create the folder {fy} inside {source} for the new financial year, but Windows refused.",
		Risk:  "Your existing backups are safe. Files for {fy} cannot be saved in the expected folder and are not backed up until the folder exists.",
		Steps: []string{"Create the folder {fy} inside {source} by hand (right-click, New, Folder).", "If that also fails, forward this email to support."},
		Vars:  []string{"fy", "source"},
	},
	{
		// P147: reported, never a block. One mail per new serial; the dashboard notice stays until acknowledged.
		Code: CodeSRC05, Title: "The source drive has changed", Kind: KindAction, Critical: true, Status: "(any; report only)", Retry: "no", Class: "serial",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The disk that holds {source} is not the one recorded at setup (its volume serial number changed). This is expected after a disk was replaced or restored from a backup. The backup went on as normal.",
		Risk:  "Not if the disk was changed on purpose. If nobody changed it, the backup may be reading a different disk than before.",
		Steps: []string{"If the disk was replaced or restored on purpose: open the dashboard and acknowledge the notice.", "If nobody changed the disk, call support before the next backup."},
		Vars:  []string{"source"},
	},

	// Backup target (both legs)
	{
		Code: CodeDST07, Title: "Backup target is this server", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoSupport},
		What:  "The backup location {dest} points back to this server, not to a separate NAS or the cloud. A copy on the same machine does not protect you, so we stopped.",
		Risk:  "Nothing was copied or deleted. But until this is fixed you have no separate copy from this backup.",
		Steps: []string{"Do not click anything on the dashboard for this message.", phraseFwd + " The backup location setting is wrong and must be corrected."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeDST08, Title: "Backup target is a different disk or bucket", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "{dest} carries a different backup marker than the one this server uses. It may be another NAS, another disk, or a different cloud bucket. We stopped so your files are not written to the wrong place.",
		Risk:  "Nothing was copied or deleted. Your last good backup ({last_good}) is wherever the original backup location is.",
		Steps: []string{`If you or support replaced the NAS, disk or bucket on purpose: open the dashboard and click "Use this as the backup target".`, "If not, or if unsure: do not click; call support."},
		Vars:  []string{"dest", "last_good"},
	},
	{
		Code: CodeDST09, Title: "New empty backup target", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou},
		What:  "{dest} is empty, but this server has backed up to a different location before. This is normal after a new NAS, disk or bucket was set up; it is a problem if the location was changed by mistake.",
		Risk:  "Nothing was copied or deleted. Your older backup copy is still at the previous location.",
		Steps: []string{`If this new location is expected: open the dashboard and click "Use this as the backup target". The first full copy then starts by itself and can take several nights.`, "If you did not expect a new location: do not click; call support."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeDST10, Title: "Backup target has files but no backup marker", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoSupport},
		What:  "{dest} already holds files but not the backup's marker file. It may be a different disk or folder. We stopped so we do not overwrite or delete anything in it.",
		Risk:  "Nothing was copied or deleted, there or anywhere else.",
		Steps: []string{`Do not click "Use this as the backup target" unless support tells you to.`, phraseFwd},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeDST11, Title: "NAS is full", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoYou, WhoIT},
		What:  "The NAS has {free} free, but the next backup of {fy} needs about {needed}. We did not start, so the NAS does not fill up completely.",
		Risk:  "Your existing backup on the NAS is safe. Changes made after {last_good} are not yet on the NAS.",
		Steps: []string{"Free space on the NAS or add a disk. Do not delete the backup's own folders (the FY folders and _versions); old versions in _versions are removed automatically after their keep period.", "Then press Run now on the dashboard. Call support if unsure what to delete."},
		Vars:  []string{"free", "fy", "needed", "last_good"},
	},
	{
		Code: CodeDST12, Title: "Backup target could not be checked", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Before copying, the backup checks that {dest} is the right place and counts what is already there. That check failed, so nothing was copied.",
		Risk:  "Nothing was copied or deleted. Changes made after {last_good} are not yet in the {target}.",
		Steps: []string{phraseNext, "If you get this mail, " + phraseFwd},
		Vars:  []string{"dest", "last_good", "target"},
	},
	{
		Code: CodeDST13, Title: "Backup marker file is unreadable", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The backup's marker file (.AAM_TARGET_MOUNTED) at {dest} is damaged, so we cannot prove this is the right backup location.",
		Risk:  "Nothing was copied or deleted. Changes made after {last_good} are not yet in the {target}.",
		Steps: []string{"Do not delete or edit the marker file.", phraseFwd},
		Vars:  []string{"dest", "last_good", "target"},
	},
	{
		// P183: one mail when a destination is switched off while it still has open problems. They stay open
		// until someone approves closing them on the dashboard; nothing else is mailed for them while it is off.
		Code: CodeDST14, Title: "Backup destination turned off with open problems", Kind: KindWarning, Status: "(switched off)", Retry: "-", Class: "",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The {target} was turned off on {when}. These problems were still open: {faults}. This is the last mail about them while it stays off.",
		Risk:  "There are no backups to the {target} while it is turned off. The copy already there is kept as it is.",
		Steps: []string{"If the {target} was turned off on purpose: open the dashboard and approve closing these problems.", "If not, turn its schedule back on in Settings, or call support."},
		Vars:  []string{"target", "when", "faults"},
	},
	{
		// #19, P260: a destination that holds one source layout blocks backups in the other.
		Code: CodeDST15, Title: "Source layout changed", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The source layout was changed from year folders to whole folder (or the reverse). {dest} holds the other layout, so nothing was changed.",
		Risk:  "Nothing was copied or deleted. The backup already at {dest} is kept as it is.",
		Steps: []string{"If the layout was changed by mistake: set it back, and the next backup runs as before.", "If the change is wanted: point this destination at a new, empty folder or prefix, then approve it on the dashboard. Call support if unsure."},
		Vars:  []string{"dest"},
	},

	// NAS
	{
		Code: CodeNAS01, Title: "NAS not reachable", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou},
		What:  "The office NAS ({nas_host}) did not answer on the network, so the office NAS backup of {fy} did not run.",
		Risk:  "Your existing NAS backup is safe. Changes made after {last_good} are not yet on the NAS. The online backup is not affected.",
		Steps: []string{"Check that the NAS is switched on and its network cable is plugged in.", "Then press Run now on the dashboard. If it fails again, forward this email to support."},
		Vars:  []string{"nas_host", "fy", "last_good"},
	},
	{
		Code: CodeNAS02, Title: "NAS did not wake up", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "We sent the wake-up signal to the NAS ({nas_host}), but it did not start within 15 minutes.",
		Risk:  "Your existing NAS backup is safe. Changes made after {last_good} are not yet on the NAS.",
		Steps: []string{"Switch the NAS on by hand and press Run now on the dashboard.", "Tell support: the automatic wake-up needs checking."},
		Vars:  []string{"nas_host", "last_good"},
	},
	{
		Code: CodeNAS03, Title: "NAS refused the login", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "The NAS refused the backup's user name or password, or that user may no longer write to {dest}. This usually happens after a NAS password was changed.",
		Risk:  "Your existing NAS backup is safe. Nothing new reaches the NAS until the login works.",
		Steps: []string{"If the NAS password was changed, enter the new one on the dashboard Settings page (NAS password).", "Otherwise forward this email to support."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeNAS04, Title: "NAS connection conflict (error 1219)", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "Windows already holds a connection to the NAS under a different user name, and would not open a second one for the backup.",
		Risk:  "Your existing NAS backup is safe. Nothing new reaches the NAS until this is fixed.",
		Steps: []string{"Restart the server if possible; this clears old connections.", "If it happens again, forward this email to support."},
		Vars:  nil,
	},
	{
		Code: CodeNAS05, Title: "NAS free space could not be measured", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "We could not measure the free space on the NAS, so we did not start (a full NAS could stop the backup half-way).",
		Risk:  "Your existing NAS backup is safe. Changes made after {last_good} are not yet on the NAS.",
		Steps: []string{phraseNext, "If you get this mail, " + phraseFwd},
		Vars:  []string{"last_good"},
	},
	{
		Code: CodeNAS06, Title: "NAS was not confirmed switched off", Kind: KindWarning, Status: "(finish)", Retry: "no", Class: "shutdown",
		Who:   []Who{WhoYou},
		What:  "The backups finished, but the NAS ({nas_host}) did not confirm it switched off. This has happened {count} nights in a row.",
		Risk:  "No. Your backup is fine. The NAS only uses power while it stays on.",
		Steps: []string{"Check the NAS and switch it off by hand if it is still on.", "Tell support if this keeps happening."},
		Vars:  []string{"nas_host", "count"},
	},
	{
		Code: CodeNAS07, Title: "Network or share error on the NAS", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The connection to the NAS share dropped or failed during the office NAS backup of {fy}.",
		Risk:  "Your existing NAS backup is safe; nothing is deleted after an error. Changes made after {last_good} may not be on the NAS yet.",
		Steps: []string{"Check the NAS and its network cable.", phraseNext + " If it fails again, forward this email to support."},
		Vars:  []string{"fy", "last_good"},
	},

	// Cloud
	{
		Code: CodeCLD01, Title: "Cannot reach Google Cloud", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou, WhoIT},
		What:  "The server could not connect to Google Cloud (no internet, a name lookup problem or a firewall), so the online backup of {fy} did not run.",
		Risk:  "Your existing online backup is safe. Changes made after {last_good} are not yet in the cloud. The NAS backup is not affected.",
		Steps: []string{"Check that the server has internet (open a web page on it).", "Then press Run now on the dashboard. If it fails again, forward this email to support."},
		Vars:  []string{"fy", "last_good"},
	},
	{
		Code: CodeCLD02, Title: "Secure connection to Google blocked (firewall/antivirus)", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoIT},
		What:  "Your firewall or antivirus (for example HTTPS or web protection) is inspecting the secure connection to Google, so Google rejects it.",
		Risk:  "Your existing online backup is safe. Changes made after {last_good} are not yet in the cloud.",
		Steps: []string{"Your IT person must exclude storage.googleapis.com and oauth2.googleapis.com from HTTPS inspection for this server.", "Then press Run now on the dashboard."},
		Vars:  []string{"last_good"},
	},
	{
		Code: CodeCLD03, Title: "Google Cloud refused the login", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Google refused the backup's cloud key (it may have expired, been deleted, or lost its permissions).",
		Risk:  "Your existing online backup is safe. Nothing new reaches the cloud until a valid key is installed.",
		Steps: []string{phraseFwd + " The cloud key must be renewed.", "Do not create or delete anything in the Google Cloud Console yourself."},
		Vars:  nil,
	},
	{
		Code: CodeCLD04, Title: "Cloud key missing or invalid", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The cloud key stored on this server is missing or is not a valid Google service-account key.",
		Risk:  "Your existing online backup is safe. Nothing new reaches the cloud until a valid key is installed.",
		Steps: []string{phraseFwd + " Support installs the key again on the Settings page or with aam set-secret gcs_key_json."},
		Vars:  nil,
	},
	{
		Code: CodeCLD05, Title: "Not allowed to save in the bucket", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Google accepted the login, but did not allow saving files in {dest}.",
		Risk:  "Your existing online backup is safe. Nothing new reaches the cloud until the permission is restored.",
		Steps: []string{phraseFwd + " The key needs the Storage Object Admin role on this bucket."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeCLD06, Title: "Bucket not found", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The cloud bucket in {dest} does not exist, or the key cannot see it.",
		Risk:  "If the bucket was deleted, the online copy may be gone; your files on this server and on the NAS are not affected. Nothing new reaches the cloud.",
		Steps: []string{phraseFwd + " Do not create a new bucket yourself."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeCLD07, Title: "Google Cloud account or quota problem", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Google stopped the upload because of the cloud account (for example billing, a quota or a storage limit).",
		Risk:  "Your existing online backup is safe. Nothing new reaches the cloud until the account problem is fixed.",
		Steps: []string{phraseFwd + " Support checks the Google Cloud billing and quota pages."},
		Vars:  nil,
	},

	// Deletions (P43, P45, SAFE-4): applied and reported, never held.
	{
		Code: CodeDEL01, Title: "Many files were deleted from the backup", TitleDest: true, Kind: KindAction, Critical: true, Status: "(any; report only)", Retry: "no", Class: "deletion",
		Who:   []Who{WhoYou},
		What:  "The {target} of {fy} removed {count} files from the backup, more than the set limit of {allowance}, because they were deleted, moved or renamed on the server. Folders with the most deletions: {top_folders}",
		Risk:  "Not yet. The removed files are kept for 90 days among the backup's old versions and can be restored.",
		Steps: []string{"Check with your staff that these files were deleted or moved on purpose. If so, nothing is needed.", "If not, call support at once: the files can be restored for 90 days."},
		Vars:  []string{"target", "fy", "count", "allowance", "top_folders"},
	},

	// Snapshot (P54, P157, ARCHITECTURE s5)
	{
		Code: CodeSNP01, Title: "Backups are running without a snapshot", Kind: KindAction, Critical: true, Status: "(any; report only)", Retry: "no", Class: "snapshot",
		Who:   []Who{WhoSupport},
		What:  "The {target} has run without a snapshot of the source drive for {days} nights in a row, so it read the files directly from the drive.",
		Risk:  "Files that were open at backup time may have been skipped. All other files are backed up.",
		Steps: []string{phraseFwd + " The Windows snapshot service (Volume Shadow Copy) on the server needs checking."},
		Vars:  []string{"target", "days"},
	},

	// Checks
	{
		Code: CodeCHK01, Title: "Daily check found differences after the copy", Kind: KindAction, Status: "CHECK_FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "After the {target} of {fy}, the check found {count} files that differ between {source} and the backup.",
		Risk:  "Those files may not be backed up correctly. All other files were checked and are fine.",
		Steps: []string{phraseNext + " (it copies and checks again at the next backup).", "If you get this mail again, forward it to support; the list of files is on the dashboard."},
		Vars:  []string{"target", "fy", "count", "source"},
	},
	{
		Code: CodeCHK02, Title: "Daily check could not run", Kind: KindAction, Status: "CHECK_FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} copied the files, but the check after the copy could not run, so we cannot prove the copy is complete.",
		Risk:  "Probably not, but it is not proven for the latest changes.",
		Steps: []string{phraseNext, "If you get this mail again, " + phraseFwd},
		Vars:  []string{"target", "fy"},
	},

	// Clock
	{
		// P55, P72: no confirmed clock, no backup. Backup runs wait (QUEUED) and are tried again every few minutes;
		// a "Verify now" ends FAILED with this code. Class "clock": the incident closes at the first confirmed check
		// (that is the mail "when back", ARCHITECTURE s11).
		Code: CodeCLK02, Title: "Backups paused: the server clock could not be checked", Kind: KindInfo, Status: "(paused; Verify now FAILED)", Retry: "-", Class: "clock",
		Who:   []Who{WhoIT},
		What:  "The server could not reach the internet to check its clock, so backups and checks are paused. They start again by themselves once the clock can be checked.",
		Risk:  "Your existing backups are safe. Work saved while backups are paused is not backed up yet.",
		Steps: []string{"Check that the server has internet access.", "If it has, ask your IT person to allow HTTPS (port 443) to storage.googleapis.com. You get a mail when backups run again."},
		Vars:  nil,
	},
	{
		// P29: a verified wrong clock pauses backups (QUEUED, tried again every few minutes, MISSED at the deadline).
		// Also the maintenance row and a refused "Verify now" end FAILED with this code.
		// P49, PRD: a wrong clock that pauses backups is a critical mail, so P164's 7-day reminder applies (P188).
		Code: CodeCLK03, Title: "Backups paused: the server clock is wrong", Kind: KindAction, Critical: true, Status: "(paused; maintenance and Verify now FAILED)", Retry: "no", Class: "clock",
		Who:   []Who{WhoIT},
		What:  "The server's date or time is {skew}. A wrong date can put files in the wrong financial year, so backups, checks and year changes are paused until the clock is right. The dashboard shows a clock warning.",
		Risk:  "Your existing backups are safe. Work saved while backups are paused is not backed up yet.",
		Steps: []string{"Ask your IT person to correct the server's date and time. If the date is more than 15 hours off (for example years back after a power cut), set the date and time by hand: Windows does not correct so large an error by itself. Otherwise use Windows Settings, Time and language, Sync now; if that does not correct it, set the date and time by hand.", "Nothing else is needed: backups start again by themselves a few minutes after the clock is right, and you get a mail then."},
		Vars:  []string{"skew"},
	},

	// Financial year
	{
		Code: CodeFY01, Title: "Final backup of the previous financial year never succeeded", Kind: KindAction, Critical: true, Status: "(maintenance)", Retry: "no", Class: "final",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The last backup of {fy} to the {target} has not succeeded since 1 April, and the deadline {deadline} has passed. The backup has stopped trying {fy} for this location until you decide.",
		Risk:  "Changes made to {fy} files after {last_good} are not in this backup. Everything else is backed up normally.",
		Steps: []string{`Open the dashboard. Click "Try 7 more days" to keep trying (fix the problem shown there first), or "Accept and retire" if the missing changes do not matter.`, "If unsure, call support before clicking."},
		Vars:  []string{"fy", "target", "deadline", "last_good"},
	},
	{
		// P185: an old year found empty at its final backup is held like FY-01; the FY-01 text ("has not
		// succeeded ... the deadline has passed") would be false here, so it has its own wording.
		Code: CodeFY04, Title: "Previous financial-year folder is empty at its final backup", Kind: KindAction, Critical: true, Status: "(backup)", Retry: "no", Class: "final",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The final backup of {fy} to the {target} found the {fy} folder empty at the source and at the backup. An empty old year is unusual, so it is not closed automatically. The backup has stopped trying {fy} for this location until you decide.",
		Risk:  "If {fy} files were moved or deleted by mistake, they are not in this backup. Everything else is backed up normally.",
		Steps: []string{`Check that the {fy} folder should really be empty. Open the dashboard. Click "Try 7 more days" if the files should be there (put them back first), or "Accept and retire" if the year is empty on purpose.`, "If unsure, call support before clicking."},
		Vars:  []string{"fy", "target", "deadline", "last_good"},
	},
	{
		Code: CodeFY03, Title: "Next financial-year folder could not be created", Kind: KindWarning, Status: "(maintenance)", Retry: "no", Class: "system",
		Who:   []Who{WhoIT},
		What:  "The backup tried to create the folder {fy} inside {source} for the coming financial year, but Windows refused.",
		Risk:  "No, not yet. Files saved in {fy} are backed up once the folder exists.",
		Steps: []string{"Create the folder {fy} inside {source} by hand.", "If that fails too, forward this email to support."},
		Vars:  []string{"fy", "source"},
	},
	{
		// P78, P115: one incident per year, not per destination (the NAS and the cloud read the same source
		// folder), so one mail. The pass of that year stops; the folder is never created again; the backup
		// resumes by itself at the next run once a folder of that year is back.
		Code: CodeFY05, Title: "Financial-year folder missing or renamed", Kind: KindAction, Critical: true, Status: "FAILED", Retry: "no", Class: "yearfolder",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The folder of {fy}, named {folder}, is no longer in {source}. It was backed up before, so it may have been renamed, moved or deleted. The backup of {fy} has stopped; the other years are backed up as normal.",
		Risk:  "Your backup copy of {fy} is safe and unchanged: nothing was copied or deleted. Work saved in {fy} is not protected until the folder is back.",
		Steps: []string{"Check on the server what happened to {folder}. If it was renamed, give it back its name (small changes of capitals or spaces are fine); if it was moved or deleted, put it back.", "The next backup continues by itself and you get one more mail. The program never creates this folder again by itself. If unsure, call support."},
		Vars:  []string{"fy", "folder", "source"},
	},
	{
		// P192 (replaces "back up both" of FY-4 for v1): the year stops on both destinations with one mail per
		// year naming the folders (P164), and resumes by itself once only one matching folder is left.
		Code: CodeFY06, Title: "Two folders for one financial year", Kind: KindAction, Critical: true, Status: "FAILED", Retry: "no", Class: "yearfolder",
		Who:   []Who{WhoYou},
		What:  "{source} has more than one folder for {fy}: {folders}. The backup cannot tell which one is right, so the backup of {fy} has stopped; the other years are backed up as normal.",
		Risk:  "Your backup copy of {fy} is safe and unchanged: nothing was copied or deleted. Work saved in {fy} is not protected until only one folder is left.",
		Steps: []string{"Keep one folder for {fy}: move the files of the others into it, then delete the empty ones.", "The next backup continues by itself and you get one more mail. If unsure, call support."},
		Vars:  []string{"fy", "folders", "source"},
	},

	// Weekly audit
	{
		Code: CodeAUD01, Title: "Weekly safety audit found differences", Kind: KindAction, Status: "AUDIT_FAILED", Retry: "no", Class: "audit",
		Who:   []Who{WhoSupport},
		What:  "The weekly safety audit compared every file of {fy} and found {count} files that differ between {source} and the {target}.",
		Risk:  "Those files may not be backed up correctly. Do not delete anything.",
		Steps: []string{phraseFwd + " The list of files is on the dashboard (run details)."},
		Vars:  []string{"fy", "count", "source", "target"},
	},
	{
		Code: CodeAUD02, Title: "Weekly safety audit could not finish", Kind: KindWarning, Status: "AUDIT_INCOMPLETE", Retry: "no", Class: "audit",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The weekly safety audit of the {target} could not finish. This does not mean your files differ.",
		Risk:  "No. The nightly backups and daily checks continue.",
		Steps: []string{"Nothing if it works next week.", "Tell support if it keeps happening."},
		Vars:  []string{"target"},
	},

	// Skipped (locked or unreadable) files: one mail per run listing the paths (A6), at 3 nights (ARCHITECTURE s13).
	{
		Code: CodeLCK01, Title: "Files have not been backed up for 3 nights or more", Kind: KindAction, Critical: true, Status: "(SKIPPED_FILES)", Retry: "no", Class: "locked",
		Who:   []Who{WhoYou},
		What:  "{count} files or folders could not be read for the {target} of {fy} on 3 or more nights in a row (the longest for {days} nights), so their latest versions are not in the backup: {paths}",
		Risk:  "The latest versions of these files are not in the backup. All other files are backed up.",
		Steps: []string{"Close the programs that keep these files open (for example Tally or Excel) before the backup time, or check that the backup may read them.", "If they must stay open, tell support."},
		Vars:  []string{"count", "target", "fy", "days", "paths"},
	},

	// Names Windows cannot hand to rclone (P159): skipped every night without failing the run, one mail per year
	// folder when they first appear and one when they are gone (P164).
	{
		Code: CodeNAM01, Title: "Some file or folder names cannot be backed up", Kind: KindAction, Status: "(SKIPPED_FILES)", Retry: "no", Class: "names",
		Who:   []Who{WhoYou},
		What:  "{count} files or folders in {fy} have a name that cannot be copied (it ends in a dot or a space, or is a reserved Windows name such as NUL), so they are left out of the backup on at least one destination: {paths}",
		Risk:  "These files or folders are not in the backup on at least one destination. All other files are backed up and old copies are cleaned up as normal.",
		Steps: []string{"Rename each one: remove the dot or space at the end of the name, or give a reserved name such as NUL another name.", "The next backup copies them; you get one more mail when none are left."},
		Vars:  []string{"count", "fy", "paths"},
	},

	// Runs
	{
		Code: CodeRUN01, Title: "Backup reached its time limit", Kind: KindWarning, Status: "PARTIAL time_limit", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The {target} of {fy} reached its time limit and stopped; the rest follows in the next backup. You get this mail when it happens on the number of nights in a row set under Settings, Mail, Time-limit nights before a mail (3 unless changed); fewer nights are shown on the dashboard only.",
		Risk:  "Files not yet copied are protected by the older backup copy only.",
		Steps: []string{"Tell support: the time limit may be too short, or the changes too big for one night.", "You get one more mail when a night finishes in time."},
		Vars:  []string{"target", "fy"},
	},
	{
		Code: CodeRUN02, Title: "Some files could not be copied", Kind: KindWarning, Status: "PARTIAL errors", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoYou},
		What:  "During the {target} of {fy}, {count} files could not be copied. All other files were copied. No files were deleted from the backup in this run.",
		Risk:  "The latest versions of those files are not in the backup yet.",
		Steps: []string{phraseNext + " (the next backup tries them again).", "If you get this mail again, forward it to support; the list is on the dashboard."},
		Vars:  []string{"target", "fy", "count"},
	},
	{
		Code: CodeRUN03, Title: "A financial year was skipped: no time left in the backup window", Kind: KindWarning, Status: "MISSED budget", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The {target} ran out of its nightly time before it reached {fy}, so {fy} was skipped in this run.",
		Risk:  "Changes to {fy} after {last_good} wait for the next backup.",
		Steps: []string{"Nothing if this happens once.", "If it keeps happening, tell support: the time limit may be too short."},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeRUN04, Title: "Backup was interrupted", Kind: KindAction, Status: "ABANDONED", Retry: "after_crash row", Class: "run_failed",
		Who:   []Who{WhoYou},
		What:  "The {target} of {fy} was interrupted (the server restarted or the backup program stopped) and the automatic re-run did not succeed.",
		Risk:  "Your existing backup is safe. Changes made after {last_good} may not be backed up yet.",
		Steps: []string{"If the server restarted for Windows Update: nothing; the next backup runs again.", "Tell support if this keeps happening."},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeRUN05, Title: "Backup was interrupted twice and was stopped", Kind: KindAction, Critical: true, Status: "ABANDONED", Retry: "no", Class: "crash_loop",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} was interrupted twice in a row, so it was not started a third time.",
		Risk:  "Changes made after {last_good} are not backed up to this location until it is fixed.",
		Steps: []string{phraseFwd + " (urgent).", "Support can start it again with Run now once the cause is fixed."},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeRUN06, Title: "Scheduled backup did not run", Kind: KindWarning, Status: "MISSED gap/superseded", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "{missed} scheduled runs of the {target} did not take place (the server was off, or the backup was still busy with earlier work).",
		Risk:  "Nothing was changed. Changes made after {last_good} wait for the next backup.",
		Steps: []string{"Nothing if the next backup works.", "Tell support if this keeps happening: the server may be switched off at night."},
		Vars:  []string{"missed", "target", "last_good"},
	},
	{
		Code: CodeRUN07, Title: "Initial backup complete: nightly protection active", Kind: KindInfo, Status: "SUCCESS", Retry: "-", Class: "",
		Who:   []Who{WhoNobody},
		What:  "The first full copy to the {target} has finished ({gb}). From now on only changes are copied each night.",
		Risk:  "No. Your files are now protected in the {target}.",
		Steps: []string{"Nothing. If you do not get the Monday weekly report, call us."},
		Vars:  []string{"target", "gb"},
	},

	// System
	{
		Code: CodeSYS03, Title: "Backup overdue", Kind: KindAction, Critical: true, Status: "(watchdog)", Retry: "no", Class: "stale",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "There has been no good backup to the {target} since {last_good}, longer than its schedule allows.",
		Risk:  "Changes made after {last_good} may not be backed up yet.",
		Steps: []string{"Open the dashboard and look at the latest runs of the {target}.", phraseFwd},
		Vars:  []string{"target", "last_good"},
	},
	{
		Code: CodeSYS05, Title: "Server disk almost full", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT},
		What:  "The server disk that holds the backup program's records has only {free} free, so the backup did not start.",
		Risk:  "Your existing backups are safe. Nothing new is backed up until space is freed.",
		Steps: []string{"Free space on the server's system disk (C:).", "Call support if unsure what to delete."},
		Vars:  []string{"free"},
	},
	{
		Code: CodeSYS10, Title: "Backup database was restored from last night's copy", Kind: KindWarning, Status: "(startup)", Retry: "-", Class: "",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The backup program's records were damaged and were restored from the copy of {when}. Records of runs after that time are missing.",
		Risk:  "No. Your backups themselves are not affected; only the history shown on the dashboard is shorter.",
		Steps: []string{"Nothing. Tell support if this happens again."},
		Vars:  []string{"when"},
	},
	{
		Code: CodeSYS11, Title: "Backup database is damaged and could not be restored", Kind: KindAction, Critical: true, Status: "(watchdog fallback)", Retry: "no", Class: "system",
		Who:   []Who{WhoSupport},
		What:  "The backup program's records are damaged and no good copy could be opened, so the backup program does not start.",
		Risk:  "Your existing backups are safe, but no new backups run until this is fixed.",
		Steps: []string{phraseFwd + " (urgent)."},
		Vars:  nil,
	},
	{
		Code: CodeSYS12, Title: "Settings file is invalid: backups stopped", Kind: KindAction, Critical: true, Status: "(watchdog fallback)", Retry: "no", Class: "system",
		Who:   []Who{WhoSupport},
		What:  "The backup program's settings file has an error, so the backup program does not start.",
		Risk:  "Your existing backups are safe, but no new backups run until this is fixed.",
		Steps: []string{phraseFwd + " Do not edit the settings file by hand."},
		Vars:  nil,
	},
	{
		Code: CodeSYS13, Title: "Unexpected program error", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Something unexpected went wrong in the backup program during the {target}.",
		Risk:  "Your existing backup is safe. Changes made after {last_good} may not be backed up yet.",
		Steps: []string{phraseFwd},
		Vars:  []string{"target", "last_good"},
	},
	{
		Code: CodeSYS14, Title: "Stored passwords cannot be read", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The backup program could not read its stored passwords and keys on this server.",
		Risk:  "Your existing backups are safe, but no new backups run until this is fixed.",
		Steps: []string{phraseFwd + " (urgent)."},
		Vars:  nil,
	},
	{
		Code: CodeSYS15, Title: "Watchdog cannot save its notes: no automatic restarts", Kind: KindAction, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoSupport},
		What:  "The watchdog, which restarts the backup program if it stops or freezes, cannot save its own notes file on this server.",
		Risk:  "Your existing backups are safe. Until this is fixed the watchdog will not restart or end the backup program, so a stopped program stays stopped.",
		Steps: []string{phraseFwd},
		Vars:  nil,
	},

	// Dashboard
	{
		Code: CodeWEB01, Title: "The dashboard cannot start: its port is in use", Kind: KindAction, Status: "(dashboard)", Retry: "no", Class: "service",
		Who:   []Who{WhoIT},
		What:  "The dashboard cannot start: port {port} is used by another program.",
		Risk:  "Your backups are not affected and go on as usual. Only the dashboard is not available.",
		Steps: []string{"Stop the other program, or change the dashboard port with an answers file, then restart the backup service."},
		Vars:  []string{"port"},
	},

	// Service (watchdog)
	{
		Code: CodeSVC01, Title: "Backup service stopped and could not be restarted", Kind: KindAction, Critical: true, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoSupport},
		What:  "The backup program on the server is stopped and could not be started again automatically.",
		Risk:  "Your existing backups are safe, but no new backups run until it is fixed.",
		Steps: []string{phraseFwd + " (urgent)."},
		Vars:  nil,
	},
	{
		Code: CodeSVC02, Title: "Backup service hung while stopping and was killed", Kind: KindWarning, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The backup program did not stop properly and was ended by the watchdog.",
		Risk:  "No. An interrupted backup re-runs by itself.",
		Steps: []string{"Nothing. Tell support if this keeps happening."},
		Vars:  nil,
	},
	{
		Code: CodeSVC03, Title: "Automatic restart paused (already restarted in the last 24 hours)", Kind: KindAction, Critical: true, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoSupport},
		What:  "The backup program was already restarted automatically within the last 24 hours, so the watchdog does not restart it again, to avoid a loop.",
		Risk:  "Your existing backups are safe, but no new backups run until it is fixed.",
		Steps: []string{phraseFwd + " (urgent)."},
		Vars:  nil,
	},
	{
		Code: CodeSVC04, Title: "Backup service stopped responding and was restarted", Kind: KindWarning, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The backup program stopped responding and was restarted by the watchdog.",
		Risk:  "No. An interrupted backup re-runs by itself.",
		Steps: []string{"Nothing. Tell support if this keeps happening."},
		Vars:  nil,
	},

	// Tool
	{
		Code: CodeTOOL01, Title: "Backup tool version mismatch", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The copy tool on the server is {version}, not the version this backup program was tested with.",
		Risk:  "Your existing backups are safe. Nothing new is backed up until the right version is installed.",
		Steps: []string{phraseFwd + " Support reinstalls the backup program."},
		Vars:  []string{"version"},
	},
	{
		Code: CodeTOOL02, Title: "Backup tool stopped making progress and was stopped", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} made no progress for 30 minutes (or ran past its time) and was stopped.",
		Risk:  "Your existing backup is safe; nothing is deleted after a stop. Changes made after {last_good} may not be backed up yet.",
		Steps: []string{phraseNext, "If you get this mail, " + phraseFwd},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeTOOL03, Title: "Backup tool missing or cannot start", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The copy tool the backup needs is missing on the server or could not start (an antivirus may have blocked it).",
		Risk:  "Your existing backups are safe. Nothing new is backed up until it is fixed.",
		Steps: []string{phraseFwd},
		Vars:  nil,
	},
	{
		Code: CodeTOOL04, Title: "Backup tool result could not be trusted", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} ended in an unexpected way, so we cannot prove every file was copied.",
		Risk:  "Your existing backup is safe; nothing is deleted in this case. Changes made after {last_good} may not be backed up yet.",
		Steps: []string{phraseNext + " (it re-checks every file).", "If you get this mail again, " + phraseFwd},
		Vars:  []string{"target", "fy", "last_good"},
	},

	// Mail and reports
	{
		Code: CodeMAIL01, Title: "Gmail rejected the app password", Kind: KindNone, Status: "(banner + Event Log 2100)", Retry: "-", Class: "mail",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "Gmail refused the app password, so the backup program cannot send emails.",
		Risk:  "Backups continue, but you will not be told about problems by email.",
		Steps: []string{"Create a new app password in the Google account of the sending address and paste it on the dashboard Settings page."},
		Vars:  nil,
	},
	{
		Code: CodeMAIL02, Title: "Mail could not be sent", Kind: KindNone, Status: "(banner + Event Log 2100)", Retry: "-", Class: "mail",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "The backup program could not send an email (no connection to the mail server, or the mail was refused).",
		Risk:  "Backups continue, but you may miss a warning by email. The dashboard shows every problem.",
		Steps: []string{"Check the server's internet connection.", "If this banner stays, call support."},
		Vars:  nil,
	},
	{
		Code: CodeRPT01, Title: "No backups recorded in this period", Kind: KindNone, Status: "(report line)", Retry: "-", Class: "",
		Who:   []Who{WhoSupport},
		What:  "No backup run of the {target} was recorded in {period}.",
		Risk:  "Changes made after {last_good} may not be backed up.",
		Steps: []string{"Call support now."},
		Vars:  []string{"target", "period", "last_good"},
	},
}
