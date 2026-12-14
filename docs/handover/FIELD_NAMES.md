# Field Names: One Name In Every Tool

AAM Cloud Setup and the NAS file write a values file. The installer reads the files and fills its boxes. The labels in the files are the labels of the installer boxes (without the hint in brackets). One line is `Label: value`. The first line is a title. The files are plain text (ASCII or UTF-8). A password is never in a file.

| Field name (the label) | Filled by | Installer page | Settings field that changes it later |
|---|---|---|---|
| Firm Name | AAM Cloud Setup (`AAM Cloud values.txt`) | Firm And Cloud | Files To Back Up > Firm Name |
| Cloud Storage Name | AAM Cloud Setup | Firm And Cloud | Cloud > Cloud Storage Name |
| Folder In The Cloud Storage | AAM Cloud Setup | Firm And Cloud | Cloud > Folder In The Cloud Storage |
| Cloud Key File | AAM Cloud Setup (the file name; the key file is in the same folder) | Cloud Key | Cloud > Google Cloud Key (Service-Account Key), button Upload Key |
| Email Service | AAM Cloud Setup (Gmail) | Email Server | Email > Email Server (SMTP Host) |
| Email Server Name | AAM Cloud Setup (smtp.gmail.com) | Email Server | Email > Email Server (SMTP Host) |
| Email Port | AAM Cloud Setup (587) | Email Server | Email > Email Server Port (SMTP Port) |
| Email Account | AAM Cloud Setup (the Gmail that sends) | Email Account | Email > Email Server User Name |
| App Password | Nobody. The line is a comment. Paste the password (Ctrl+V). | Email Account | Email > Email Password (For Gmail: App Password), button Save Password |
| Sender Address | Not written (empty means the account). Read if a file has it. | Email Account | Email > Sender Address |
| Alerts Go To | AAM Cloud Setup (the address of the test mail) | Email Recipients | Email > Alert Recipients |
| Reports Go To | Not written. Read if a file has it. | Email Recipients | Email > Report Recipients |
| NAS Path | The NAS file (`AAM NAS values.txt`) | NAS (Optional) | NAS > NAS Folder Path |
| NAS User | The NAS file | NAS (Optional) | NAS > NAS User Name |
| NAS Password | Nobody. The line is a comment. Type the password. | NAS (Optional) | NAS > NAS Password, button Save NAS Password |
| NAS Shuts Down After Backup (Yes or No) | The NAS file | NAS (Optional), the tick box "Shut The NAS Down After Its Backup" | NAS > Turn Off The NAS After The Backup |
| NAS Turns On By Itself (Yes or No) | The NAS file. No: the two wake boxes stay empty. | NAS Wake-Up (Optional) | NAS > Turn On The NAS Before The Backup (Wake-On-LAN) |
| NAS MAC Address | The NAS file | NAS Wake-Up (Optional) | NAS > Wake-On-LAN MAC Address |
| NAS Broadcast Address | The NAS file | NAS Wake-Up (Optional) | NAS > Wake-On-LAN Broadcast Address |
| NAS IP Address | The NAS file. Information only: the installer has no box for it. If the server cannot find the NAS by name, type the IP address in NAS Path. | none | none |

## What the installer does with the files

- It looks for `AAM Cloud values.txt` in its own folder, and for `AAM NAS values.txt` in its own folder and in the `NAS` folder next to it. If both NAS files exist, it uses the newer one by file time and says which. With the same file time it uses the one in the NAS folder and says so (it does not say "newer").
- It sets the key file box to the Cloud Key File found by its FILE NAME: next to the values file, then next to the installer. The path that Cloud Setup saw does not matter, so Cloud Setup can run on another PC and the key and the values file can be copied into the kit folder on any drive (P305). A full path is used only if no file of that name is in those folders. If the named file is not there, or no file names the key, and exactly one `*-aam-key.json` is in its folder, it takes that one.
- Only the key file and no values file: the first question page says `Found the key file <name> (no values file).` and `Cloud Storage Name: type it. It is in AAM Cloud values.txt or in the Cloud Setup summary.` (the key file does not hold the cloud storage name). The same line shows whenever the key is found but the Cloud Storage Name box is empty.
- A value that fails the check of its box is not filled (the box stays empty). Unknown lines are ignored. Every box stays editable and every test button still runs.
- The first question page (Firm And Cloud) says `Filled from (check each page):` and, one line for each file, the name and the title line (`made <date> on <PC>`), so the person sees which client it is from, or `No values files found: type the values by hand`. The button `Load Values File...` reads a file from another folder.
- It never fills: the source folder, the source layout, the dashboard logins and port, the times, the passwords.
- A silent install with `/ANSWERS` does not use the values files.
