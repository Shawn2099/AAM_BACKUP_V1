' Helper of the NAS preparation for AAM Backup (P303). Run it with cscript. Plain VBScript:
' it needs only what every Windows from Vista and Server 2008 has. It changes nothing by itself,
' except that "privinf" writes the output file you name. It never sees a password.
'
'   cscript //nologo nas_net.vbs bcast IP MASK              prints BCAST=... and NET=...
'   cscript //nologo nas_net.vbs pick [SERVERIP]            picks the network card of this PC
'   cscript //nologo nas_net.vbs pickdata FILE [SERVERIP]   the same, rows from a text file (tests)
'   cscript //nologo nas_net.vbs sid USER                   prints SID=... of a local user
'   cscript //nologo nas_net.vbs ingroup USER               prints ADMIN=YES if the local user is in Administrators
'   cscript //nologo nas_net.vbs privinf EXPORT OUT SID [USER]  builds the INF for the remote shutdown right
'
' A row of card data is: IP|MASK|GATEWAY|MAC|DESCRIPTION
Option Explicit

Function Octets(s)
    Dim p, i, r(3)
    Octets = Null
    p = Split(Trim(s), ".")
    If UBound(p) <> 3 Then Exit Function
    For i = 0 To 3
        If Len(p(i)) = 0 Or Len(p(i)) > 3 Then Exit Function
        If Not IsNumeric(p(i)) Then Exit Function
        If CInt(p(i)) < 0 Or CInt(p(i)) > 255 Then Exit Function
        r(i) = CInt(p(i))
    Next
    Octets = r
End Function

Function BitAnd(a, b)
    BitAnd = a And b
End Function

' Returns "BCAST|NET" or "" for bad input. The mask must be contiguous (ones, then zeros).
Function Calc(ip, mask)
    Dim a, m, i, bc(3), nt(3), seenZero, b, k
    Calc = ""
    a = Octets(ip): m = Octets(mask)
    If IsNull(a) Or IsNull(m) Then Exit Function
    seenZero = False
    For i = 0 To 3
        For k = 7 To 0 Step -1
            b = (m(i) \ (2 ^ k)) Mod 2
            If b = 0 Then
                seenZero = True
            ElseIf seenZero Then
                Exit Function
            End If
        Next
    Next
    For i = 0 To 3
        nt(i) = a(i) And m(i)
        bc(i) = a(i) Or (255 - m(i))
    Next
    Calc = bc(0) & "." & bc(1) & "." & bc(2) & "." & bc(3) & "|" & nt(0) & "." & nt(1) & "." & nt(2) & "." & nt(3)
End Function

Function SameNet(ip1, ip2, mask)
    Dim a, b, m, i
    SameNet = False
    a = Octets(ip1): b = Octets(ip2): m = Octets(mask)
    If IsNull(a) Or IsNull(b) Or IsNull(m) Then Exit Function
    For i = 0 To 3
        If (a(i) And m(i)) <> (b(i) And m(i)) Then Exit Function
    Next
    SameNet = True
End Function

Function IsVirtual(d)
    Dim l, w, i
    l = LCase(d)
    w = Array("virtual", "vmware", "vethernet", "hyper-v", "bluetooth", "loopback", "tap-", "tunnel", "pseudo", "vpn", "miniport", "wan ")
    IsVirtual = False
    For i = 0 To UBound(w)
        If InStr(l, w(i)) > 0 Then IsVirtual = True
    Next
End Function

Function UsableIp(ip)
    Dim a
    UsableIp = False
    a = Octets(ip)
    If IsNull(a) Then Exit Function
    If a(0) = 0 Or a(0) = 127 Or a(0) >= 224 Then Exit Function
    If a(0) = 169 And a(1) = 254 Then Exit Function
    UsableIp = True
End Function

' rows: array of strings IP|MASK|GATEWAY|MAC|DESC. Prints the pick and the other cards.
Sub PickFrom(rows, serverIp)
    Dim i, f, best, bestScore, score, mask, how, bhow
    best = -1: bestScore = -1
    For i = 0 To UBound(rows)
        f = Split(rows(i), "|")
        If UBound(f) >= 4 Then
            If UsableIp(f(0)) And Len(f(3)) >= 17 Then
                score = 1: how = "first"
                If Not IsVirtual(f(4)) Then score = score + 10
                If Len(f(2)) > 0 Then score = score + 4: how = "gateway"
                If Len(serverIp) > 0 Then
                    If SameNet(f(0), serverIp, f(1)) Then score = score + 100: how = "subnet"
                End If
                If score > bestScore Then bestScore = score: best = i: bhow = how
            End If
        End If
    Next
    If best < 0 Then
        WScript.Echo "NONE"
        Exit Sub
    End If
    f = Split(rows(best), "|")
    Dim c
    c = Calc(f(0), f(1))
    WScript.Echo "IP=" & f(0)
    WScript.Echo "MASK=" & f(1)
    WScript.Echo "MAC=" & UCase(Replace(f(3), "-", ":"))
    WScript.Echo "DESC=" & f(4)
    WScript.Echo "HOW=" & bhow
    If c <> "" Then WScript.Echo "BCAST=" & Split(c, "|")(0)
    For i = 0 To UBound(rows)
        If i <> best Then
            f = Split(rows(i), "|")
            If UBound(f) >= 4 Then
                If UsableIp(f(0)) Then WScript.Echo "OTHER=" & f(0) & " / " & UCase(Replace(f(3), "-", ":")) & " / " & f(4)
            End If
        End If
    Next
End Sub

Function LiveRows()
    Dim wmi, col, o, i, rows(), n, ips, masks, gw, g
    n = -1
    ReDim rows(63)
    On Error Resume Next
    Set wmi = GetObject("winmgmts:\\.\root\cimv2")
    If Err.Number <> 0 Then LiveRows = Array(): Exit Function
    Set col = wmi.ExecQuery("SELECT * FROM Win32_NetworkAdapterConfiguration WHERE IPEnabled=TRUE")
    If Err.Number <> 0 Then LiveRows = Array(): Exit Function
    For Each o In col
        ips = o.IPAddress: masks = o.IPSubnet: gw = o.DefaultIPGateway
        g = ""
        If IsArray(gw) Then
            For i = 0 To UBound(gw)
                If InStr(gw(i), ".") > 0 And gw(i) <> "0.0.0.0" Then g = gw(i): Exit For
            Next
        End If
        If IsArray(ips) And IsArray(masks) Then
            For i = 0 To UBound(ips)
                If InStr(ips(i), ".") > 0 And n < 62 Then
                    n = n + 1
                    rows(n) = ips(i) & "|" & masks(i) & "|" & g & "|" & o.MACAddress & "|" & o.Description
                End If
            Next
        End If
    Next
    If n < 0 Then
        LiveRows = Array()
    Else
        ReDim Preserve rows(n)
        LiveRows = rows
    End If
End Function

Function SidOf(u)
    Dim wmi, col, o
    SidOf = ""
    On Error Resume Next
    Set wmi = GetObject("winmgmts:\\.\root\cimv2")
    Set col = wmi.ExecQuery("SELECT SID FROM Win32_UserAccount WHERE LocalAccount=TRUE AND Name='" & Replace(u, "'", "''") & "'")
    For Each o In col
        SidOf = o.SID
    Next
End Function

' Is the local user a member of the local Administrators group? (group found by SID: any language)
Function InAdmins(u)
    Dim wmi, col, g, gname, m
    InAdmins = False
    On Error Resume Next
    Set wmi = GetObject("winmgmts:\\.\root\cimv2")
    Set col = wmi.ExecQuery("SELECT Name FROM Win32_Group WHERE LocalAccount=TRUE AND SID='S-1-5-32-544'")
    For Each g In col
        gname = g.Name
    Next
    If Len(gname) = 0 Then Exit Function
    For Each m In GetObject("WinNT://./" & gname & ",group").Members
        If LCase(m.Name) = LCase(u) Then InAdmins = True
    Next
End Function

' Reads a secedit export (Unicode or ANSI), writes an INF that holds ONLY the line
' SeRemoteShutdownPrivilege with the old list plus *SID.
Sub PrivInf(exportFile, outFile, sid, uname)
    Dim fso, ts, line, cur, had, list, fmt, t, out, pos
    Set fso = CreateObject("Scripting.FileSystemObject")
    cur = "": had = False
    For fmt = -1 To 0 Step 1
        Err.Clear
        On Error Resume Next
        Set ts = fso.OpenTextFile(exportFile, 1, False, fmt)
        If Err.Number = 0 Then
            Do While Not ts.AtEndOfStream
                line = ts.ReadLine
                If LCase(Left(Trim(line), 26)) = "seremoteshutdownprivilege " Or LCase(Left(Trim(line), 25)) = "seremoteshutdownprivilege" Then
                    pos = InStr(line, "=")
                    If pos > 0 Then cur = Trim(Mid(line, pos + 1)): had = True
                End If
            Loop
            ts.Close
        End If
        On Error GoTo 0
        If had Then Exit For
    Next
    Dim parts, i, found
    found = False
    If Len(cur) > 0 Then
        parts = Split(cur, ",")
        For i = 0 To UBound(parts)
            If LCase(Trim(Replace(parts(i), "*", ""))) = LCase(sid) Then found = True
            ' secedit /export lists a local user by name, not by *SID (seen on Windows 11)
            If Len(uname) > 0 Then
                If LCase(Trim(parts(i))) = LCase(uname) Then found = True
                If LCase(Trim(parts(i))) = LCase(CreateObject("WScript.Network").ComputerName & "\" & uname) Then found = True
            End If
        Next
    End If
    If found Then
        list = cur
    ElseIf Len(cur) > 0 Then
        list = cur & ",*" & sid
    Else
        list = "*" & sid
    End If
    Set out = fso.CreateTextFile(outFile, True, True)
    out.WriteLine "[Unicode]"
    out.WriteLine "Unicode=yes"
    out.WriteLine "[Version]"
    out.WriteLine "signature=""$CHICAGO$"""
    out.WriteLine "Revision=1"
    out.WriteLine "[Privilege Rights]"
    out.WriteLine "SeRemoteShutdownPrivilege = " & list
    out.Close
    If found Then WScript.Echo "HAD=YES" Else WScript.Echo "HAD=NO"
    If had Then WScript.Echo "OLD=" & cur Else WScript.Echo "OLD="
    WScript.Echo "NEW=" & list
End Sub

Dim a, c, rows, fso2, ts2, lst, ln, sv
Set a = WScript.Arguments
If a.Count < 1 Then WScript.Echo "ERROR usage": WScript.Quit 2
Select Case LCase(a(0))
    Case "bcast"
        If a.Count < 3 Then WScript.Echo "ERROR usage": WScript.Quit 2
        c = Calc(a(1), a(2))
        If c = "" Then WScript.Echo "ERROR bad address or mask": WScript.Quit 1
        WScript.Echo "BCAST=" & Split(c, "|")(0)
        WScript.Echo "NET=" & Split(c, "|")(1)
    Case "pick"
        sv = "": If a.Count >= 2 Then sv = a(1)
        rows = LiveRows()
        If UBound(rows) < 0 Then WScript.Echo "NONE" Else PickFrom rows, sv
    Case "pickdata"
        If a.Count < 2 Then WScript.Echo "ERROR usage": WScript.Quit 2
        sv = "": If a.Count >= 3 Then sv = a(2)
        Set fso2 = CreateObject("Scripting.FileSystemObject")
        On Error Resume Next
        Set ts2 = fso2.OpenTextFile(a(1), 1)
        If Err.Number <> 0 Then WScript.Echo "ERROR cannot read the data file": WScript.Quit 1
        On Error GoTo 0
        lst = ""
        Do While Not ts2.AtEndOfStream
            ln = Trim(ts2.ReadLine)
            If Len(ln) > 0 Then lst = lst & ln & vbLf
        Loop
        ts2.Close
        If Len(lst) = 0 Then WScript.Echo "NONE" Else PickFrom Split(Left(lst, Len(lst) - 1), vbLf), sv
    Case "sid"
        If a.Count < 2 Then WScript.Echo "ERROR usage": WScript.Quit 2
        c = SidOf(a(1))
        If c = "" Then WScript.Echo "ERROR no such local user": WScript.Quit 1
        WScript.Echo "SID=" & c
    Case "ingroup"
        If a.Count < 2 Then WScript.Echo "ERROR usage": WScript.Quit 2
        If InAdmins(a(1)) Then WScript.Echo "ADMIN=YES" Else WScript.Echo "ADMIN=NO"
    Case "privinf"
        If a.Count < 4 Then WScript.Echo "ERROR usage": WScript.Quit 2
        If a.Count >= 5 Then PrivInf a(1), a(2), a(3), a(4) Else PrivInf a(1), a(2), a(3), ""
    Case Else
        WScript.Echo "ERROR usage": WScript.Quit 2
End Select
