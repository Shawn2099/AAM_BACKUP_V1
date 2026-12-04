package faults

// Canonical fault code constants (03 s6, 04 s3).
const (
	CodeSRC01 = "AAM-SRC-01"
	CodeSRC02 = "AAM-SRC-02"
	CodeSRC03 = "AAM-SRC-03"
	CodeSRC04 = "AAM-SRC-04"
	CodeSRC05 = "AAM-SRC-05"

	CodeDST07 = "AAM-DST-07"
	CodeDST08 = "AAM-DST-08"
	CodeDST09 = "AAM-DST-09"
	CodeDST10 = "AAM-DST-10"
	CodeDST11 = "AAM-DST-11"
	CodeDST12 = "AAM-DST-12"
	CodeDST13 = "AAM-DST-13"
	CodeDST14 = "AAM-DST-14"

	CodeNAS01 = "AAM-NAS-01"
	CodeNAS02 = "AAM-NAS-02"
	CodeNAS03 = "AAM-NAS-03"
	CodeNAS04 = "AAM-NAS-04"
	CodeNAS05 = "AAM-NAS-05"
	CodeNAS06 = "AAM-NAS-06"
	CodeNAS07 = "AAM-NAS-07"

	CodeCLD01 = "AAM-CLD-01"
	CodeCLD02 = "AAM-CLD-02"
	CodeCLD03 = "AAM-CLD-03"
	CodeCLD04 = "AAM-CLD-04"
	CodeCLD05 = "AAM-CLD-05"
	CodeCLD06 = "AAM-CLD-06"
	CodeCLD07 = "AAM-CLD-07"

	CodeDEL01 = "AAM-DEL-01"

	CodeSNP01 = "AAM-SNP-01"

	CodeCHK01 = "AAM-CHK-01"
	CodeCHK02 = "AAM-CHK-02"

	CodeCLK02 = "AAM-CLK-02"
	CodeCLK03 = "AAM-CLK-03"

	CodeFY01 = "AAM-FY-01"
	CodeFY03 = "AAM-FY-03"
	CodeFY04 = "AAM-FY-04"
	CodeFY05 = "AAM-FY-05" // a backed-up year folder is missing or renamed: that year stops (P78, P115, P191)
	CodeFY06 = "AAM-FY-06" // two folders match one year: that year stops until one is left (P192)

	CodeAUD01 = "AAM-AUD-01"
	CodeAUD02 = "AAM-AUD-02"

	CodeLCK01 = "AAM-LCK-01"

	CodeNAM01 = "AAM-NAM-01"
	CodeNAM02 = "AAM-NAM-02" // two source names that look identical: rclone backs up only one (U1)

	CodeRUN01 = "AAM-RUN-01"
	CodeRUN02 = "AAM-RUN-02"
	CodeRUN03 = "AAM-RUN-03"
	CodeRUN04 = "AAM-RUN-04"
	CodeRUN05 = "AAM-RUN-05"
	CodeRUN06 = "AAM-RUN-06"
	CodeRUN07 = "AAM-RUN-07"

	CodeSYS03 = "AAM-SYS-03"
	CodeSYS05 = "AAM-SYS-05"
	CodeSYS10 = "AAM-SYS-10"
	CodeSYS11 = "AAM-SYS-11"
	CodeSYS12 = "AAM-SYS-12"
	CodeSYS13 = "AAM-SYS-13"
	CodeSYS14 = "AAM-SYS-14"
	CodeSYS15 = "AAM-SYS-15"

	CodeSVC01 = "AAM-SVC-01"
	CodeSVC02 = "AAM-SVC-02"
	CodeSVC03 = "AAM-SVC-03"
	CodeSVC04 = "AAM-SVC-04"

	CodeTOOL01 = "AAM-TOOL-01"
	CodeTOOL02 = "AAM-TOOL-02"
	CodeTOOL03 = "AAM-TOOL-03"
	CodeTOOL04 = "AAM-TOOL-04"

	CodeMAIL01 = "AAM-MAIL-01"
	CodeMAIL02 = "AAM-MAIL-02"
	CodeRPT01  = "AAM-RPT-01"
)
