package faults

const (
	phraseNext  = "Do nothing if the next backup works. AAM Backup sends an email only if it fails again."
	phraseFwd   = "Send this email to support."
	phraseAgain = "If you get this email again, send it to support."

	// weeklyReportLine is the promise of RUN-07. It is left out when the weekly report is turned off.
	weeklyReportLine = " You get the weekly report each Monday morning. If it does not come, contact support."

	// srcNoButtonStep is SRC-03 step 2 where the card has no "Stop Backing Up This Folder" button (the current
	// financial year, and every email).
	srcNoButtonStep = "If someone emptied or moved this folder on purpose, contact support. Do not move the files back."
)

var catalog = []Fault{
	// Source folder
	{
		Code: CodeSRC01, Title: "Source folder not found", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "AAM Backup cannot find {source} on the main server. The {target} of {fy} did not run.",
		Risk:  "Your backup is safe. AAM Backup did not copy or delete anything. Files that you save after {last_good} are not backed up until you fix this.",
		Steps: []string{"Make sure that {source} opens in File Explorer on the main server. If a drive is not connected, connect it. If someone renamed or moved the folder, give it its first name and move it to its first place.", "Then press Run Backup Now. Or wait for the next backup. If you cannot find the folder, send this email to support."},
		Vars:  []string{"source", "target", "fy", "last_good"},
	},
	{
		Code: CodeSRC02, Title: "Source folder cannot be read", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport, WhoIT},
		What:  "AAM Backup cannot open {source}. Someone can have changed the permissions of the folder.",
		Risk:  "Your backup is safe. AAM Backup did not copy or delete anything. Files that you save after {last_good} are not backed up until you fix this.",
		Steps: []string{phraseFwd + " Support makes sure that the backup account can read the folder.", "Do not change the permissions of the folder."},
		Vars:  []string{"source", "last_good"},
	},
	{
		Code: CodeSRC03, Title: "The source folder is empty but the backup has files", Kind: KindAction, Status: "BLOCKED g1", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou},
		What:  "{source} has no files, but the {target} has {count} files of {fy}. AAM Backup stopped the backup. This prevents an empty or disconnected folder from removing your backup.",
		Risk:  "No. AAM Backup did not delete anything from the backup. Your files of {fy} are still in the {target}.",
		Steps: []string{"Look in {source} on the main server for your files. If a drive is not connected, connect it. If someone moved the files by mistake, move them back. The next backup then continues by itself.", `Press "Stop Backing Up This Folder (Keep The Backup)" on the dashboard only if someone emptied or moved this folder on purpose. If you are not sure, contact support.`},
		Vars:  []string{"source", "target", "count", "fy"},
	},
	{
		Code: CodeSRC04, Title: "Financial-year folder could not be created", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "AAM Backup tried to make the folder {fy} in {source} for the new financial year. Windows did not allow it.",
		Risk:  "Your backups are safe. AAM Backup cannot save files for {fy} in the expected folder. AAM Backup does not back up these files until the folder exists.",
		Steps: []string{"Make the folder {fy} in {source}. Right-click, choose New, then choose Folder.", "If this also fails, send this email to support."},
		Vars:  []string{"fy", "source"},
	},
	{
		// P147: reported, never a block. One mail per new serial; the dashboard notice stays until acknowledged.
		Code: CodeSRC05, Notice: true, Title: "The source drive is different", Kind: KindAction, Critical: true, Status: "(any; report only)", Retry: "no", Class: "serial",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The disk that holds {source} is not the disk that AAM Backup saved at setup. Windows shows it as a different disk. This is normal after someone replaces the disk or restores it from a backup. The backup continued as usual.",
		Risk:  "No, if someone changed the disk on purpose. If nobody changed it, AAM Backup can read a different disk than before.",
		Steps: []string{"If someone replaced or restored the disk on purpose, your backups are fine. Send this email to support to clear the notice.", "If nobody changed the disk, contact support before the next backup."},
		Vars:  []string{"source"},
	},

	// Backup target (both legs)
	{
		Code: CodeDST07, Title: "The destination is the main server", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoSupport},
		What:  "The backup destination ({dest}) is the main server. It is not a separate NAS or the cloud. A copy on the main server does not protect you. AAM Backup stopped.",
		Risk:  "AAM Backup did not copy or delete anything. Until you fix this, you have no separate backup.",
		Steps: []string{"Do not press any button on the dashboard for this email.", phraseFwd + " The destination setting is wrong. Support must fix it."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeDST08, Title: "The destination is a different disk or cloud storage", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "{dest} has a different backup marker (a small file that shows which backup belongs here). It can be a different NAS, disk or cloud storage. AAM Backup stopped. This prevents AAM Backup from writing your files to the wrong place.",
		Risk:  "AAM Backup did not copy or delete anything. Your last good backup ({last_good}) is in the first destination.",
		Steps: []string{`If you or support replaced the NAS, disk or cloud storage on purpose, press "Use This Destination" on the dashboard.`, "If you did not, or you are not sure, do not press it. Contact support."},
		Vars:  []string{"dest", "last_good"},
	},
	{
		Code: CodeDST09, Title: "New empty destination", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou},
		What:  "{dest} is empty, but the main server saved to a different destination before. This is normal after someone sets up a new NAS, disk or cloud storage. It is a problem if someone changed the destination by mistake.",
		Risk:  "AAM Backup did not copy or delete anything. Your older backup is still in the first destination.",
		Steps: []string{`If you expect this new destination, press "Use This Destination" on the dashboard. AAM Backup then starts the first full backup by itself. It can take several nights.`, "If you do not expect a new destination, do not press it. Contact support."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeDST10, Title: "The destination has files but no backup marker", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoSupport},
		What:  "{dest} has files, but it does not have the backup marker file. It can be a different disk or folder. AAM Backup stopped. This prevents AAM Backup from overwriting or deleting the files.",
		Risk:  "AAM Backup did not copy or delete anything, there or in any other place.",
		Steps: []string{"Do not change or delete the files at the destination. Only support can approve this destination.", phraseFwd},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeDST11, Title: "NAS is full", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoYou, WhoIT},
		What:  "Free space on the NAS: {free}. AAM Backup needs {needed} free before it starts a backup of {fy}. AAM Backup did not start. This prevents the NAS from becoming full.",
		Risk:  "Your backup on the NAS is safe. The NAS does not yet have the changes that you made after {last_good}.",
		Steps: []string{"Make more free space on the NAS, or add a disk. Do not delete the backup folders (the FY folders and _versions, the folder of old versions). AAM Backup removes old versions in _versions by itself when they are old enough.", "Then press Run Backup Now. If you are not sure what to delete, contact support."},
		Vars:  []string{"free", "fy", "needed", "last_good"},
	},
	{
		Code: CodeDST12, Title: "The destination cannot be checked", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Before AAM Backup copies files, it checks that {dest} is the correct place. It also counts the files that are there. That check failed. AAM Backup did not copy anything.",
		Risk:  "AAM Backup did not copy or delete anything. The {target} does not yet have the changes that you made after {last_good}.",
		Steps: []string{phraseNext, phraseAgain},
		Vars:  []string{"dest", "last_good", "target"},
	},
	{
		Code: CodeDST13, Title: "AAM Backup cannot read the backup marker file", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The backup marker file (.AAM_TARGET_MOUNTED) at {dest} is damaged. AAM Backup cannot prove that this is the correct destination.",
		Risk:  "AAM Backup did not copy or delete anything. The {target} does not yet have the changes that you made after {last_good}.",
		Steps: []string{"Do not delete or change the marker file.", phraseFwd},
		Vars:  []string{"dest", "last_good", "target"},
	},
	{
		// P183: one mail when a destination is switched off while it still has open problems. They stay open
		// until someone approves closing them on the dashboard; nothing else is mailed for them while it is off.
		Code: CodeDST14, Title: "The destination is turned off and has open problems", Kind: KindWarning, Status: "(switched off)", Retry: "-", Class: "",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "Someone turned off the {target} on {when}. These problems are still open: {faults}. This is the last email about them while the {target} is off.",
		Risk:  "AAM Backup does not run the {target} while it is turned off. AAM Backup keeps the backup that is there.",
		Steps: []string{`If someone turned off the {target} on purpose, press "Close These Problems" on the dashboard.`, "If not, turn on the schedule again in Settings. Or contact support."},
		Vars:  []string{"target", "when", "faults"},
	},
	{
		// #19, P260: a destination that holds one source layout blocks backups in the other.
		Code: CodeDST15, Title: "The source layout is different", Kind: KindAction, Status: "BLOCKED target", Retry: "no", Class: "blocked",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "Someone changed the source layout from FY folders to the whole folder (or the reverse). {dest} has the other layout. AAM Backup did not change anything.",
		Risk:  "AAM Backup did not copy or delete anything. AAM Backup keeps the backup that is at {dest}.",
		Steps: []string{"If the change is a mistake, change the layout back to the first layout. The next backup then runs as before.", "If you want the change, set this destination to a new, empty folder or prefix (the folder name in the cloud storage). Then approve it on the dashboard. If you are not sure, contact support."},
		Vars:  []string{"dest"},
	},

	// NAS
	{
		Code: CodeNAS01, Title: "NAS not reachable", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou},
		What:  "The NAS ({nas_host}) did not answer on the network. The NAS backup of {fy} did not run.",
		Risk:  "Your backup on the NAS is safe. The NAS does not yet have the changes that you made after {last_good}. The cloud backup is not affected.",
		Steps: []string{"Make sure that the NAS is turned on and that its network cable is connected.", "Then press Run Backup Now. If it fails again, send this email to support."},
		Vars:  []string{"nas_host", "fy", "last_good"},
	},
	{
		Code: CodeNAS02, Title: "The NAS did not start", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "AAM Backup tried to turn on the NAS ({nas_host}) with Wake-on-LAN. The NAS did not start.",
		Risk:  "Your backup on the NAS is safe. The NAS does not yet have the changes that you made after {last_good}.",
		Steps: []string{"Turn on the NAS by hand. Then press Run Backup Now.", "Contact support. The automatic wake-up must be checked."},
		Vars:  []string{"nas_host", "last_good"},
	},
	{
		Code: CodeNAS03, Title: "The NAS did not accept the login", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "The NAS did not accept the user name or password of AAM Backup, or this user cannot write to {dest} now. This usually happens after someone changes the NAS password.",
		Risk:  "Your backup on the NAS is safe. AAM Backup cannot copy new files to the NAS until the login works.",
		Steps: []string{"If someone changed the NAS password, open Settings on the dashboard. Type the new password in the section \"NAS Password\". Then press \"Save NAS Password\".", "If not, send this email to support."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeNAS04, Title: "NAS connection conflict (error 1219)", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "Windows already has a connection to the NAS with a different user name. Windows does not allow a second connection for the backup.",
		Risk:  "Your backup on the NAS is safe. AAM Backup cannot copy new files to the NAS until you fix this.",
		Steps: []string{"If you can, restart the main server. This removes the old connections.", "If it happens again, send this email to support."},
		Vars:  nil,
	},
	{
		Code: CodeNAS05, Title: "AAM Backup cannot measure the free space on the NAS", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "AAM Backup cannot measure the free space on the NAS. AAM Backup did not start, because a full NAS can stop the backup before the end.",
		Risk:  "Your backup on the NAS is safe. The NAS does not yet have the changes that you made after {last_good}.",
		Steps: []string{phraseNext, phraseAgain},
		Vars:  []string{"last_good"},
	},
	{
		Code: CodeNAS06, Title: "The NAS did not confirm that it turned off", Kind: KindWarning, Status: "(finish)", Retry: "no", Class: "shutdown",
		Who:   []Who{WhoYou},
		What:  "The backups finished, but the NAS ({nas_host}) did not confirm that it turned off. This happened on {count} nights in a row.",
		Risk:  "No. Your backup is safe. The NAS uses power only while it is on.",
		Steps: []string{"Look at the NAS. If it is on, turn it off by hand.", "If this happens again, contact support."},
		Vars:  []string{"nas_host", "count"},
	},
	{
		Code: CodeNAS07, Title: "Network error on the NAS", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The connection to the NAS stopped during the NAS backup of {fy}.",
		Risk:  "Your backup on the NAS is safe. AAM Backup does not delete anything after an error. The NAS can miss the changes that you made after {last_good}.",
		Steps: []string{"Look at the NAS and its network cable.", phraseNext + " If it fails again, send this email to support."},
		Vars:  []string{"fy", "last_good"},
	},

	// Cloud
	{
		Code: CodeCLD01, Title: "Cannot reach Google Cloud", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoYou, WhoIT},
		What:  "AAM Backup cannot connect to Google Cloud. The reason can be no internet, a DNS problem (a name lookup problem) or a firewall. The cloud backup of {fy} did not run.",
		Risk:  "Your backup in the cloud is safe. The cloud does not yet have the changes that you made after {last_good}. The NAS backup is not affected.",
		Steps: []string{"Make sure that the main server has internet. Open a web page on the main server to test it.", "Then press Run Backup Now. If it fails again, send this email to support."},
		Vars:  []string{"fy", "last_good"},
	},
	{
		Code: CodeCLD02, Title: "A firewall or antivirus blocks the secure connection to Google", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoIT},
		What:  "Your firewall or antivirus (for example HTTPS or web protection) examines the secure connection to Google. Google does not accept it.",
		Risk:  "Your backup in the cloud is safe. The cloud does not yet have the changes that you made after {last_good}.",
		Steps: []string{"Your IT person must exclude storage.googleapis.com and oauth2.googleapis.com from HTTPS inspection for the main server.", "Then press Run Backup Now."},
		Vars:  []string{"last_good"},
	},
	{
		Code: CodeCLD03, Title: "Google Cloud did not accept the login", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Google did not accept the cloud key of AAM Backup. The key can be expired, deleted, or without permissions.",
		Risk:  "Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until it has a valid key.",
		Steps: []string{phraseFwd + " Support must renew the cloud key.", "Do not make or delete anything in the Google Cloud Console yourself."},
		Vars:  nil,
	},
	{
		Code: CodeCLD04, Title: "Cloud key missing or invalid", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The cloud key on the main server is missing, or it is not a valid Google service-account key.",
		Risk:  "Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until it has a valid key.",
		Steps: []string{phraseFwd + " Support installs the key again. For this, support presses \"Upload Key\" in Settings or uses aam set-secret gcs_key_json."},
		Vars:  nil,
	},
	{
		Code: CodeCLD05, Title: "AAM Backup is not allowed to write in the cloud storage", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Google accepted the login, but it does not allow AAM Backup to write files in {dest}.",
		Risk:  "Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until the permission is correct.",
		Steps: []string{phraseFwd + " The key needs the Storage Object Admin role on this cloud storage."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeCLD06, Title: "Cloud storage not found", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The cloud storage in {dest} does not exist, or the key cannot find it.",
		Risk:  "If someone deleted the cloud storage, the cloud backup can be lost. Your files on the main server and on the NAS are safe. No new files go to the cloud.",
		Steps: []string{phraseFwd + " Do not make new cloud storage yourself."},
		Vars:  []string{"dest"},
	},
	{
		Code: CodeCLD07, Title: "Google Cloud account or quota problem", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "Google stopped the upload because of a problem with the cloud account. For example: billing, a quota or a storage limit.",
		Risk:  "Your backup in the cloud is safe. AAM Backup cannot copy new files to the cloud until someone fixes the account problem.",
		Steps: []string{phraseFwd + " Support checks the Google Cloud billing and quota pages."},
		Vars:  nil,
	},

	// Deletions (P43, P45, SAFE-4): applied and reported, never held.
	{
		Code: CodeDEL01, Notice: true, Title: "Many files were deleted from the backup", TitleDest: true, Kind: KindAction, Critical: true, Status: "(any; report only)", Retry: "no", Class: "deletion",
		Who:        []Who{WhoYou},
		What:       "The {target} of {fy} removed {count} files from the backup. This is more than the limit of {allowance}. Someone deleted, moved or renamed the files on the main server. Folders with the most deletions: {top_folders}",
		Risk:       "No, not yet. The NAS keeps the removed files for {retention_days} days in the old versions (_versions). Support can get them back.",
		Steps:      []string{"Ask your staff if they deleted or moved these files on purpose. If they did, do nothing.", "If they did not, contact support now. Support can get the files back in the next {retention_days} days."},
		RiskCloud:  "No, not yet. In the cloud, Google keeps up to 2 older versions of each file for 92 days after the file was removed or changed. Support can get them back.",
		StepsCloud: []string{"Ask your staff if they deleted or moved these files on purpose. If they did, do nothing.", "If they did not, contact support now. Support can get the files back in the next 92 days."},
		Vars:       []string{"target", "fy", "count", "allowance", "top_folders", "retention_days"},
	},

	// Snapshot (P54, P157, ARCHITECTURE s5)
	{
		Code: CodeSNP01, Title: "Backups run without a snapshot", Kind: KindAction, Critical: true, Status: "(any; report only)", Retry: "no", Class: "snapshot",
		Who:   []Who{WhoSupport},
		What:  "The {target} ran without a snapshot on {days} nights in a row. A snapshot is a frozen view of the source drive. Without it, AAM Backup read the files directly from the drive.",
		Risk:  "AAM Backup can skip files that are open at backup time. AAM Backup backs up all other files.",
		Steps: []string{phraseFwd + " Support must check the Windows snapshot service (Volume Shadow Copy) on the main server."},
		Vars:  []string{"target", "days"},
	},

	// Checks
	{
		Code: CodeCHK01, Notice: true, Title: "Daily check found differences after the copy", Kind: KindAction, Status: "CHECK_FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The check after the {target} of {fy} found {count} files that are different in {source} and in the backup.",
		Risk:  "These files can be wrong in the backup. The other files that this backup copied are correct.",
		Steps: []string{"Do nothing. The next weekly check compares every file and copies the different files again. You get an email only if it fails again.", "If you get this email again, send it to support. The list of files is in Backup History."},
		Vars:  []string{"target", "fy", "count", "source"},
	},
	{
		Code: CodeCHK02, Title: "The daily check did not run", Kind: KindAction, Status: "CHECK_FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} copied the files, but the check after the copy did not run. AAM Backup cannot prove that the copy is complete.",
		Risk:  "Probably not, but AAM Backup did not prove it for the latest changes.",
		Steps: []string{phraseNext, phraseAgain},
		Vars:  []string{"target", "fy"},
	},

	// Clock
	{
		// P55, P72: no confirmed clock, no backup. Backup runs wait (QUEUED) and are tried again every few minutes;
		// a "Verify Now" ends FAILED with this code. Class "clock": the incident closes at the first confirmed check
		// (that is the mail "when back", ARCHITECTURE s11).
		Code: CodeCLK02, Title: "Backups are paused: AAM Backup cannot check the clock of the main server", Kind: KindInfo, Status: "(paused; Verify Now FAILED)", Retry: "-", Class: "clock",
		Who:   []Who{WhoIT},
		What:  "The main server cannot connect to the internet to check its clock. Backups and checks are paused. They start again by themselves when AAM Backup can check the clock.",
		Risk:  "Your existing backups are safe. Files that you save while backups are paused are not backed up yet.",
		Steps: []string{"Make sure that the main server has internet access.", "If it has, ask your IT person to allow HTTPS (port 443) to storage.googleapis.com. You get an email when backups run again."},
		Vars:  nil,
	},
	{
		// P29: a verified wrong clock pauses backups (QUEUED, tried again every few minutes, MISSED at the deadline).
		// Also the maintenance row and a refused "Verify Now" end FAILED with this code.
		// P49, PRD: a wrong clock that pauses backups is a critical mail, so P164's 7-day reminder applies (P188).
		Code: CodeCLK03, Title: "Backups are paused: the clock of the main server is wrong", Kind: KindAction, Critical: true, Status: "(paused; maintenance and Verify Now FAILED)", Retry: "no", Class: "clock",
		Who:   []Who{WhoIT},
		What:  "The date or time of the main server is {skew}. A wrong date can put files in the wrong financial year. AAM Backup paused backups, checks and year changes until the clock is correct. The dashboard shows a clock warning.",
		Risk:  "Your existing backups are safe. Files that you save while backups are paused are not backed up yet.",
		Steps: []string{"Ask your IT person to fix the date and time of the main server. If the date is more than 15 hours wrong, set the date and time by hand. Windows does not fix such a large error by itself. Otherwise, in Windows Settings choose Time and language, then press Sync now. If that does not fix it, set the date and time by hand.", "When the clock is correct, do nothing. Backups start again by themselves a few minutes later, and you get an email."},
		Vars:  []string{"skew"},
	},

	// Financial year
	{
		Code: CodeFY01, Title: "The final backup of the previous financial year did not succeed", Kind: KindAction, Critical: true, Status: "(maintenance)", Retry: "no", Class: "final",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The last {target} of {fy} did not succeed after 1 April. The deadline ({deadline}) is past. AAM Backup stopped the backup of {fy} until you decide.",
		Risk:  "Changes that you made to {fy} files after {last_good} are not in this backup. AAM Backup backs up everything else as usual.",
		Steps: []string{`Open the dashboard. Fix the problem that the dashboard shows. Then press "Try For 7 More Days" to try again. Or press "Stop Backing Up This Folder (Keep The Backup)" if the missing changes are not important.`, "If you are not sure, contact support before you press a button."},
		Vars:  []string{"fy", "target", "deadline", "last_good"},
	},
	{
		// P185: an old year found empty at its final backup is held like FY-01; the FY-01 text ("has not
		// succeeded ... the deadline has passed") would be false here, so it has its own wording.
		Code: CodeFY04, Title: "The folder of the previous financial year is empty at its final backup", Kind: KindAction, Critical: true, Status: "(backup)", Retry: "no", Class: "final",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The final {target} of {fy} found that the {fy} folder is empty in the source and in the backup. An empty old year is not usual, so AAM Backup does not close it by itself. AAM Backup stopped the backup of {fy} until you decide.",
		Risk:  "If someone moved or deleted {fy} files by mistake, the backup does not have them. AAM Backup backs up everything else as usual.",
		Steps: []string{`Find out if the {fy} folder must be empty. Open the dashboard. If the files must be there, move them back first. Then press "Try For 7 More Days". If the year is empty on purpose, press "Stop Backing Up This Folder (Keep The Backup)".`, "If you are not sure, contact support before you press a button."},
		Vars:  []string{"fy", "target", "deadline", "last_good"},
	},
	{
		Code: CodeFY03, Title: "AAM Backup could not make the next financial-year folder", Kind: KindWarning, Status: "(maintenance)", Retry: "no", Class: "system",
		Who:   []Who{WhoIT},
		What:  "AAM Backup tried to make the folder {fy} in {source} for the next financial year. Windows did not allow it.",
		Risk:  "No, not yet. AAM Backup backs up the files that you save in {fy} when the folder exists.",
		Steps: []string{"Make the folder {fy} in {source}.", "If that fails too, send this email to support."},
		Vars:  []string{"fy", "source"},
	},
	{
		// P78, P115: one incident per year, not per destination (the NAS and the cloud read the same source
		// folder), so one mail. The pass of that year stops; the folder is never created again; the backup
		// resumes by itself at the next run once a folder of that year is back.
		Code: CodeFY05, Title: "Financial-year folder missing or renamed", Kind: KindAction, Critical: true, Status: "FAILED", Retry: "no", Class: "yearfolder",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The folder of {fy}, with the name {folder}, is not in {source} now. AAM Backup backed it up before. Someone can have renamed, moved or deleted it. AAM Backup stopped the backup of {fy}. AAM Backup backs up the other years as usual.",
		Risk:  "Your backup of {fy} is safe. AAM Backup did not copy or delete anything. Files that you save in {fy} are not backed up until the folder is back.",
		Steps: []string{"Find out what happened to {folder} on the main server. If someone renamed it, give it its first name. A small change in capital letters or spaces is not a problem. If someone moved or deleted it, get it back.", "The next backup continues by itself, and you get one more email. AAM Backup never makes this folder again by itself. If you are not sure, contact support."},
		Vars:  []string{"fy", "folder", "source"},
	},
	{
		// P192 (replaces "back up both" of FY-4 for v1): the year stops on both destinations with one mail per
		// year naming the folders (P164), and resumes by itself once only one matching folder is left.
		Code: CodeFY06, Title: "Two folders for one financial year", Kind: KindAction, Critical: true, Status: "FAILED", Retry: "no", Class: "yearfolder",
		Who:   []Who{WhoYou},
		What:  "{source} has more than one folder for {fy}: {folders}. AAM Backup cannot know which folder is correct. AAM Backup stopped the backup of {fy}. AAM Backup backs up the other years as usual.",
		Risk:  "Your backup of {fy} is safe. AAM Backup did not copy or delete anything. Files that you save in {fy} are not backed up until only one folder is left.",
		Steps: []string{"Keep one folder for {fy}. Move the files from the other folders into it. Then delete the empty folders.", "The next backup continues by itself, and you get one more email. If you are not sure, contact support."},
		Vars:  []string{"fy", "folders", "source"},
	},

	// Weekly audit
	{
		Code: CodeAUD01, Title: "The weekly check found differences", Kind: KindAction, Status: "AUDIT_FAILED", Retry: "no", Class: "audit",
		Who:   []Who{WhoSupport},
		What:  "The weekly check compared every file of {fy}. It found {count} files that are different in {source} and in the {target}.",
		Risk:  "These files can be wrong in the backup. Do not delete anything.",
		Steps: []string{phraseFwd + " The list of files is in Backup History."},
		Vars:  []string{"fy", "count", "source", "target"},
	},
	{
		Code: CodeAUD02, Title: "The weekly check did not finish", Kind: KindWarning, Status: "AUDIT_INCOMPLETE", Retry: "no", Class: "audit",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The weekly check of the {target} did not finish. This does not mean that your files are different.",
		Risk:  "No. The nightly backups and daily checks continue.",
		Steps: []string{"If it works next week, do nothing.", "If it happens again, contact support."},
		Vars:  []string{"target"},
	},

	// Skipped (locked or unreadable) files: one mail per run listing the paths (A6), at 3 nights (ARCHITECTURE s13).
	{
		Code: CodeLCK01, Title: "AAM Backup did not back up some files for 3 or more nights", Kind: KindAction, Critical: true, Status: "(SKIPPED_FILES)", Retry: "no", Class: "locked",
		Who:   []Who{WhoYou},
		What:  "During the {target} of {fy}, AAM Backup could not read these files on 3 or more nights in a row. The backup does not have their latest versions: {paths}",
		Risk:  "The backup does not have the latest versions of these files. AAM Backup backs up all other files.",
		Steps: []string{"Close the programs that keep these files open (for example Tally or Excel) before the time of the backup.", "If a program must stay open, or no program has the files open, contact support."},
		Vars:  []string{"count", "target", "fy", "days", "paths"},
	},

	// Names Windows cannot hand to rclone (P159): skipped every night without failing the run, one mail per year
	// folder when they first appear and one when they are gone (P164).
	{
		Code: CodeNAM01, Title: "Some file or folder names cannot be backed up", Kind: KindAction, Status: "(SKIPPED_FILES)", Retry: "no", Class: "names",
		Who:   []Who{WhoYou},
		What:  "{count} files or folders in {fy} have a name that AAM Backup cannot copy. The name ends in a dot or a space, or it is a reserved Windows name such as NUL. AAM Backup did not back up these files or folders: {paths}",
		Risk:  "These files or folders are not in the backup. AAM Backup backs up all other files and removes old copies as usual.",
		Steps: []string{"Rename each file or folder. Remove the dot or space at the end of the name. Or give a reserved name, such as NUL, a different name.", "The next backup copies them. You get one more email when no files are left."},
		Vars:  []string{"count", "fy", "paths"},
	},

	// Runs
	{
		Code: CodeRUN01, Title: "Backup reached its time limit", Kind: KindWarning, Status: "PARTIAL time_limit", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The {target} of {fy} reached its time limit and stopped. The next backup does the rest. You get an email when this happens on the number of nights in a row that you set in Settings, Email, \"Nights At The Time Limit Before An Email\" (3 if you did not change it). For fewer nights, the dashboard shows the problem, but you get no email.",
		Risk:  "AAM Backup did not copy some files yet. Only the older backup has them.",
		Steps: []string{"Contact support. The time limit can be too short, or the changes are too big for one night.", "You get one more email when a backup finishes in time."},
		Vars:  []string{"target", "fy"},
	},
	{
		Code: CodeRUN02, Title: "Some files could not be copied", Kind: KindWarning, Status: "PARTIAL errors", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoYou},
		What:  "During the {target} of {fy}, AAM Backup could not copy {count} files. AAM Backup copied all other files. AAM Backup deleted no files from the backup.",
		Risk:  "The backup does not have the latest versions of those files yet.",
		Steps: []string{phraseNext + " The next backup tries to copy them again.", "If you get this email again, send it to support. The list is in Backup History."},
		Vars:  []string{"target", "fy", "count"},
	},
	{
		Code: CodeRUN03, Title: "AAM Backup skipped a financial year because of the time limit", Kind: KindWarning, Status: "MISSED budget", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The {target} used all of its time for the night before it reached {fy}. AAM Backup skipped {fy} in this backup.",
		Risk:  "The next backup copies the changes to {fy} that you made after {last_good}.",
		Steps: []string{"If this happens one time, do nothing.", "If it happens again, contact support. The time limit can be too short."},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeRUN04, Title: "The backup stopped before the end", Kind: KindAction, Status: "ABANDONED", Retry: "after_crash row", Class: "run_failed",
		Who:   []Who{WhoYou},
		What:  "The {target} of {fy} stopped before the end. The main server restarted, or AAM Backup stopped. The automatic second try did not succeed.",
		Risk:  "Your backup is safe. The backup can miss the changes that you made after {last_good}.",
		Steps: []string{"If the main server restarted for a Windows update, do nothing. The next backup runs again.", "If this happens again, contact support."},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeRUN05, Title: "The backup stopped before the end two times. AAM Backup did not start it again", Kind: KindAction, Critical: true, Status: "ABANDONED", Retry: "no", Class: "crash_loop",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} stopped before the end two times in a row. AAM Backup did not start it a third time.",
		Risk:  "AAM Backup does not back up the changes that you made after {last_good} until support fixes the problem.",
		Steps: []string{"Send this email to support immediately.", "When support has fixed the cause, support can start the backup again with Run Backup Now."},
		Vars:  []string{"target", "fy", "last_good"},
	},
	{
		Code: CodeRUN06, Title: "Scheduled backup did not run", Kind: KindWarning, Status: "MISSED gap/superseded", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "The {target} did not run at {missed} scheduled times. The main server was off, or the earlier backup did not finish.",
		Risk:  "AAM Backup did not change anything. The next backup copies the changes that you made after {last_good}.",
		Steps: []string{"If the next backup works, do nothing.", "If this happens again, contact support. The main server can be off at night."},
		Vars:  []string{"missed", "target", "last_good"},
	},
	{
		Code: CodeRUN07, Title: "The first full backup is complete", Kind: KindInfo, Status: "SUCCESS", Retry: "-", Class: "",
		Who:   []Who{WhoNobody},
		What:  "The first full {target} is complete ({gb}). From now, AAM Backup copies only the changes each night.",
		Risk:  "No. The {target} has all your files now.",
		Steps: []string{"Do nothing." + weeklyReportLine},
		Vars:  []string{"target", "gb"},
	},

	// System
	{
		Code: CodeSYS03, Title: "Backup overdue", Kind: KindAction, Critical: true, Status: "(watchdog)", Retry: "no", Class: "stale",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "AAM Backup has not made a good {target} since {last_good}. This is longer than the schedule allows.",
		Risk:  "The backup can miss the changes that you made after {last_good}.",
		Steps: []string{"Open the dashboard. Look at the {target} in Backup History.", phraseFwd},
		Vars:  []string{"target", "last_good"},
	},
	{
		Code: CodeSYS05, Title: "The disk of the main server is almost full", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoIT},
		What:  "The system disk (C:) of the main server is almost full. Free space: {free}. The backup did not start.",
		Risk:  "Your existing backups are safe. AAM Backup does not back up new files until there is more free space.",
		Steps: []string{"Make more free space on the system disk (C:) of the main server.", "If you are not sure what to delete, contact support."},
		Vars:  []string{"free"},
	},
	{
		Code: CodeSYS10, Title: "AAM Backup restored its records from an earlier copy", Kind: KindWarning, Status: "(startup)", Retry: "-", Class: "",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "AAM Backup found that its records are damaged. AAM Backup restored them from the copy of {when}. The records of backups after that time are missing.",
		Risk:  "No. Your backups are safe. Only the history on the dashboard is shorter.",
		Steps: []string{"Do nothing. If this happens again, contact support."},
		Vars:  []string{"when"},
	},
	{
		Code: CodeSYS11, Title: "The AAM Backup records are damaged and AAM Backup could not restore them", Kind: KindAction, Critical: true, Status: "(watchdog fallback)", Retry: "no", Class: "system",
		Who:   []Who{WhoSupport},
		What:  "The records of AAM Backup are damaged. AAM Backup cannot open a good copy. AAM Backup does not start.",
		Risk:  "Your existing backups are safe, but AAM Backup makes no new backups until you fix this.",
		Steps: []string{phraseFwd + " This is urgent."},
		Vars:  nil,
	},
	{
		Code: CodeSYS12, Title: "The settings file is not valid: backups stopped", Kind: KindAction, Critical: true, Status: "(watchdog fallback)", Retry: "no", Class: "system",
		Who:   []Who{WhoSupport},
		What:  "The settings file of AAM Backup has an error. AAM Backup does not start.",
		Risk:  "Your existing backups are safe, but AAM Backup makes no new backups until you fix this.",
		Steps: []string{phraseFwd + " Do not change the settings file by hand."},
		Vars:  nil,
	},
	{
		Code: CodeSYS13, Title: "AAM Backup had an unexpected error", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "AAM Backup had an unexpected error during the {target}.",
		Risk:  "Your backup is safe. The backup can miss the changes that you made after {last_good}.",
		Steps: []string{phraseFwd},
		Vars:  []string{"target", "last_good"},
	},
	{
		Code: CodeSYS14, Title: "AAM Backup cannot read the stored passwords", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "AAM Backup could not read its stored passwords and keys on the main server.",
		Risk:  "Your existing backups are safe, but AAM Backup makes no new backups until you fix this.",
		Steps: []string{phraseFwd + " This is urgent."},
		Vars:  nil,
	},
	{
		Code: CodeSYS15, Title: "Watchdog cannot save its notes: no automatic restarts", Kind: KindAction, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoSupport},
		What:  "The watchdog restarts AAM Backup if it stops or does not respond. The watchdog cannot save its notes file on the main server.",
		Risk:  "Your existing backups are safe. Until support fixes this, the watchdog does not restart or stop AAM Backup. If AAM Backup stops, it stays stopped.",
		Steps: []string{phraseFwd},
		Vars:  nil,
	},

	// Dashboard
	{
		Code: CodeWEB01, Title: "The dashboard cannot start: its port is in use", Kind: KindAction, Status: "(dashboard)", Retry: "no", Class: "service",
		Who:   []Who{WhoIT},
		What:  "The dashboard cannot start. Another program uses port {port}.",
		Risk:  "Your backups are safe and continue as usual. Only the dashboard is not available.",
		Steps: []string{"Ask your IT person to stop the other program that uses port {port}, or to change the dashboard port. Then restart the AAM Backup service."},
		Vars:  []string{"port"},
	},

	// Service (watchdog)
	{
		Code: CodeSVC01, Title: "AAM Backup stopped and could not be started again", Kind: KindAction, Critical: true, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoSupport},
		What:  "AAM Backup on the main server is stopped. AAM Backup could not start it again by itself.",
		Risk:  "Your existing backups are safe, but AAM Backup makes no new backups until you fix this.",
		Steps: []string{phraseFwd + " This is urgent."},
		Vars:  nil,
	},
	{
		Code: CodeSVC02, Title: "AAM Backup did not stop correctly and the watchdog ended it by force", Kind: KindWarning, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "AAM Backup did not stop correctly. The watchdog ended it by force.",
		Risk:  "No. AAM Backup starts an interrupted backup again by itself.",
		Steps: []string{"Do nothing. If this happens again, contact support."},
		Vars:  nil,
	},
	{
		Code: CodeSVC03, Title: "Automatic restart paused (AAM Backup already restarted in the last 24 hours)", Kind: KindAction, Critical: true, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoSupport},
		What:  "AAM Backup already restarted automatically in the last 24 hours. The watchdog does not restart it again. This prevents endless restarts.",
		Risk:  "Your existing backups are safe, but AAM Backup makes no new backups until you fix this.",
		Steps: []string{phraseFwd + " This is urgent."},
		Vars:  nil,
	},
	{
		Code: CodeSVC04, Title: "AAM Backup stopped responding and the watchdog restarted it", Kind: KindWarning, Status: "(watchdog)", Retry: "no", Class: "service",
		Who:   []Who{WhoNobody, WhoSupport},
		What:  "AAM Backup stopped responding. The watchdog restarted it.",
		Risk:  "No. AAM Backup starts an interrupted backup again by itself.",
		Steps: []string{"Do nothing. If this happens again, contact support."},
		Vars:  nil,
	},

	// Tool
	{
		Code: CodeTOOL01, Title: "The copy tool has a wrong version", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The copy tool (rclone) on the main server is {version}. This is not the version that we tested with AAM Backup.",
		Risk:  "Your existing backups are safe. AAM Backup makes no new backups until someone installs the correct version.",
		Steps: []string{phraseFwd + " Support installs AAM Backup again."},
		Vars:  []string{"version"},
	},
	{
		Code: CodeTOOL02, Title: "The copy tool made no progress and AAM Backup stopped it", Kind: KindAction, Status: "FAILED", Retry: "yes", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} made no progress for {minutes} minutes, or used all of its time. AAM Backup stopped it.",
		Risk:  "Your backup is safe. AAM Backup does not delete anything after a stop. The backup can miss the changes that you made after {last_good}.",
		Steps: []string{phraseNext, phraseAgain},
		Vars:  []string{"target", "fy", "last_good", "minutes"},
	},
	{
		Code: CodeTOOL03, Title: "The copy tool is missing or cannot start", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The copy tool that AAM Backup needs is missing on the main server, or it cannot start. An antivirus can block it.",
		Risk:  "Your existing backups are safe. AAM Backup makes no new backups until you fix this.",
		Steps: []string{phraseFwd},
		Vars:  nil,
	},
	{
		Code: CodeTOOL04, Title: "AAM Backup cannot trust the result of the copy tool", Kind: KindAction, Status: "FAILED", Retry: "no", Class: "run_failed",
		Who:   []Who{WhoSupport},
		What:  "The {target} of {fy} ended in an unexpected way. AAM Backup cannot prove that it copied every file.",
		Risk:  "Your backup is safe. AAM Backup does not delete anything in this case. The backup can miss the changes that you made after {last_good}.",
		Steps: []string{phraseNext + " The next backup checks every file again.", phraseAgain},
		Vars:  []string{"target", "fy", "last_good"},
	},

	// Mail and reports
	{
		Code: CodeMAIL01, Title: "The email server did not accept the user name or password", Kind: KindNone, Status: "(banner + Event Log 2100)", Retry: "-", Class: "mail",
		Who:   []Who{WhoYou, WhoSupport},
		What:  "The email server ({smtp_host}) did not accept the user name or password. AAM Backup cannot send emails.",
		Risk:  "Backups continue, but AAM Backup cannot tell you about problems by email.",
		Steps: []string{"Ask your IT person for the correct password. For Gmail, make a new app password. Open Settings on the dashboard. In the section \"Email Password\", type it and press \"Save Password\"."},
		Vars:  []string{"smtp_host"},
	},
	{
		Code: CodeMAIL02, Title: "AAM Backup could not send an email", Kind: KindNone, Status: "(banner + Event Log 2100)", Retry: "-", Class: "mail",
		Who:   []Who{WhoIT, WhoSupport},
		What:  "AAM Backup could not send an email. The main server has no connection to the email server (SMTP), or the email server did not accept the email.",
		Risk:  "Backups continue, but you can miss a warning email. The dashboard shows every problem.",
		Steps: []string{"Make sure that the main server has internet.", "If this banner stays, contact support."},
		Vars:  nil,
	},
	{
		Code: CodeRPT01, Title: "No backups recorded in this period", Kind: KindNone, Status: "(report line)", Retry: "-", Class: "",
		Who:   []Who{WhoSupport},
		What:  "AAM Backup did not record a {target} in {period}.",
		Risk:  "The backup can miss the changes that you made after {last_good}.",
		Steps: []string{"Contact support now."},
		Vars:  []string{"target", "period", "last_good"},
	},
}
