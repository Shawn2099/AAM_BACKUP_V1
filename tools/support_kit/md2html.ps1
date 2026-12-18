# A small Markdown to HTML converter for the hand-over documents (offline, no tools needed).
# Handles: headings, paragraphs, fenced code, tables, bullet and numbered lists (flat), bold, `code`, [links](url),
# and tick boxes (- [ ] item) as a printable square.
# Links to other .md files are changed to .html. Works in Windows PowerShell 5.1 and later.
function ConvertTo-InlineHtml([string]$Text) {
    $t = [System.Net.WebUtility]::HtmlEncode($Text)
    $codes = New-Object System.Collections.ArrayList
    $t = [regex]::Replace($t, '`([^`]+)`', [System.Text.RegularExpressions.MatchEvaluator]{
        param($m) [void]$codes.Add($m.Groups[1].Value); return ([char]1 + ($codes.Count - 1) + [char]2) })
    $t = [regex]::Replace($t, '\*\*(.+?)\*\*', '<strong>$1</strong>')
    $t = [regex]::Replace($t, '\[([^\]]+)\]\(([^)\s]+)\)', [System.Text.RegularExpressions.MatchEvaluator]{
        param($m)
        $u = $m.Groups[2].Value
        $u = [regex]::Replace($u, '^([^:#]+)\.md(#.*)?$', '$1.html$2')
        return '<a href="' + $u + '">' + $m.Groups[1].Value + '</a>' })
    $t = [regex]::Replace($t, ([string][char]1) + '(\d+)' + ([string][char]2), [System.Text.RegularExpressions.MatchEvaluator]{
        param($m) return '<code>' + $codes[[int]$m.Groups[1].Value] + '</code>' })
    return $t
}

function ConvertTo-AamHtml {
    param([string]$Markdown, [string]$Title, [string]$HomeLink = '', [string]$Css = '')
    $lines = $Markdown -split "\r?\n"
    $o = New-Object System.Text.StringBuilder
    $i = 0
    $para = New-Object System.Collections.ArrayList
    $flushPara = {
        if ($para.Count -gt 0) {
            [void]$o.AppendLine('<p>' + (ConvertTo-InlineHtml ($para -join ' ')) + '</p>')
            $para.Clear()
        }
    }
    while ($i -lt $lines.Count) {
        $l = $lines[$i]
        if ($l -match '^\s*```') {
            & $flushPara
            $i++
            [void]$o.AppendLine('<pre>')
            while ($i -lt $lines.Count -and $lines[$i] -notmatch '^\s*```') {
                [void]$o.AppendLine([System.Net.WebUtility]::HtmlEncode($lines[$i])); $i++
            }
            [void]$o.AppendLine('</pre>')
            $i++; continue
        }
        if ($l -match '^(#{1,6})\s+(.*)$') {
            & $flushPara
            $n = $Matches[1].Length
            [void]$o.AppendLine("<h$n>" + (ConvertTo-InlineHtml $Matches[2]) + "</h$n>")
            $i++; continue
        }
        if ($l -match '^\s*\|') {
            & $flushPara
            $rows = New-Object System.Collections.ArrayList
            while ($i -lt $lines.Count -and $lines[$i] -match '^\s*\|') { [void]$rows.Add($lines[$i]); $i++ }
            [void]$o.AppendLine('<table>')
            $first = $true
            foreach ($r in $rows) {
                $cells = ($r.Trim().Trim('|')) -split '(?<!\\)\|'
                if ($cells.Count -gt 0 -and (($cells | Where-Object { $_ -notmatch '^\s*:?-{2,}:?\s*$' }).Count -eq 0)) { continue }
                $tag = if ($first) { 'th' } else { 'td' }
                [void]$o.Append('<tr>')
                foreach ($c in $cells) { [void]$o.Append("<$tag>" + (ConvertTo-InlineHtml ($c.Trim() -replace '\\\|', '|')) + "</$tag>") }
                [void]$o.AppendLine('</tr>')
                $first = $false
            }
            [void]$o.AppendLine('</table>')
            continue
        }
        if ($l -match '^\s*([-*])\s+(.*)$' -or $l -match '^\s*(\d+)\.\s+(.*)$') {
            & $flushPara
            $ordered = $l -match '^\s*(\d+)\.\s+'
            if ($ordered) {
                $start = [int]$Matches[1]
                [void]$o.AppendLine("<ol start=`"$start`">")
            } else { [void]$o.AppendLine('<ul>') }
            while ($i -lt $lines.Count) {
                $x = $lines[$i]
                if ($ordered -and $x -match '^\s*\d+\.\s+(.*)$') { $item = $Matches[1] }
                elseif ((-not $ordered) -and $x -match '^\s*[-*]\s+(.*)$') { $item = $Matches[1] }
                else { break }
                $box = ''
                if ($item -match '^\[( |x)\]\s*') {
                    # a tick box: printed as an empty (or ticked) square, so the page can be printed and ticked by hand
                    $box = if ($Matches[1] -eq 'x') { '<span class="box">&#9745;</span> ' } else { '<span class="box">&#9744;</span> ' }
                    $item = $item -replace '^\[( |x)\]\s*', ''
                }
                [void]$o.AppendLine('<li>' + $box + (ConvertTo-InlineHtml $item) + '</li>')
                $i++
            }
            [void]$o.AppendLine($(if ($ordered) { '</ol>' } else { '</ul>' }))
            continue
        }
        if ($l -match '^\s*$') { & $flushPara; $i++; continue }
        [void]$para.Add($l.Trim()); $i++
    }
    & $flushPara
    $homeNav = ''
    if ($HomeLink) { $homeNav = '<p class="nav"><a href="' + $HomeLink + '">&larr; Back to START HERE</a></p>' }
    $t = [System.Net.WebUtility]::HtmlEncode($Title)
    return "<!DOCTYPE html>`n<html lang=`"en`"><head><meta charset=`"utf-8`"><title>$t</title>`n<style>$Css</style></head>`n<body><main>$homeNav`n$($o.ToString())</main></body></html>`n"
}
