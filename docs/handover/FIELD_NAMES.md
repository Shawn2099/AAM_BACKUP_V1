# Field Names: One Name In Every Tool

AAM Cloud Setup and the NAS file write a values file. The installer reads the files and fills its boxes. The labels in the files are the labels of the installer boxes (without the hint in brackets). One line is `Label: value`. The first line is a title. The files are plain text (ASCII or UTF-8). A password is never in a file.

| Field name (the label) | Filled by | Installer page | Settings field that changes it later |
|---|---|---|---|
| Firm Name | AAM Cloud Setup (`AAM Cloud values.txt`) | Firm And Cloud | Files To Back Up > Firm Name |
| Cloud Storage Name | AAM Cloud Setup | Firm And Cloud | Cloud > Cloud Storage Name |
| Folder In The Cloud Storage | AAM Cloud Setup | Firm And Cloud | Cloud > Folder In The Cloud Storage |
| Cloud Key File | AAM Cloud Setup (the file name; the key file is in the same folder) | Cloud Key | Cloud > Google Cloud Key (Service-Account Key) |
| Email Service | AAM Cloud Setup (Gmail) | Email Server | Email > Email Server (SMTP Host) |
| Email Server Name | AAM Cloud Setup (smtp.gmail.com) | Email Server | Email > Email Server (SMTP Host) |
| Email Port | AAM Cloud Setup (587) | Email Server | Email > Email Server Port (SMTP Port) |
| Email Account | AAM Cloud Setup (the Gmail that sends) | Email Account | Email > Email Server User Name |
| App Password | Nobody. The line is a comment. Paste the password (Ctrl+V). | Email Account | Email > Email Password |
| Sender Address | Not written (empty means the account). Read if a file has it. | Email Account | Email > Sender Address |
| Alerts Go To | AAM Cloud Setup (the address of the test mail) | Email Recipients | Email > Alert Recipients |
| Reports Go To | Not written. Read if a file has it. | Email Recipients | Email > Report Recipients |
| NAS Path | The NAS file (`AAM NAS values.txt`) | NAS (Optional) | NAS > NAS Folder Path |
| NAS User | The NAS file | NAS (Optional) | NAS > NAS User Name |
| NAS Password | Nobody. The line is a comment. Type the password. | NAS (Optional) | NAS > NAS Password |
| NAS Shuts Down After Backup (Yes or No) | The NAS file | NAS (Optional), the tick box "Shut The NAS Down After Its Backup" | NAS > Turn Off The NAS After The Backup |
| NAS Turns On By Itself (Yes or No) | The NAS file. No: the two wake boxes stay empty. | NAS Wake-Up (Optional) | NAS > Turn On The NAS Before The Backup (Wake-On-LAN) |
| NAS MAC Address | The NAS file | NAS Wake-Up (Optional) | NAS > Wake-On-LAN MAC Address |
| NAS Broadcast Address | The NAS file | NAS Wake-Up (Optional) | NAS > Wake-On-LAN Broadcast Address |
| NAS IP Address | The NAS file. Information only: the installer has no box for it. If the server cannot find the NAS by name, type the IP address in NAS Path. | none | none |

## What the installer does with the files

- It looks for `AAM Cloud values.txt` in its own folder, and for `AAM NAS values.txt` in its own folder and in the `NAS` folder next to it. If both NAS files exist, it uses the newer one by file time and says which.
- It sets the key file box to the Cloud Key File in its own folder. If no file names the key and exactly one `*-aam-key.json` is in its folder, it takes that one.
- A value that fails the check of its box is not filled (the box stays empty). Unknown lines are ignored. Every box stays editable and every test button still runs.
- The first question page says `Filled from: ...` with the name and the title line (`made <date> on <PC>`) of each file, so the person sees which client it is from, or `No values files found: type the values by hand`. The button `Load Values File...` reads a file from another folder.
- It never fills: the source folder, the source layout, the dashboard logins and port, the times, the passwords.
- A silent install with `/ANSWERS` does not use the values files.
