" Coordinates for one full-text snapshot submitted to ferretd. Vim rows and
" columns are one-based. Offsets and LSP lines and UTF-16 columns are zero-based.
function! s:Segment(text, row, col, offset) abort
  let segment = {'row': a:row, 'col': a:col, 'offset': a:offset, 'size': strlen(a:text)}
  if strchars(a:text) != segment.size
    let bytes = [0]
    let offset = 0
    for code in str2list(a:text)
      if code > 0xffff
        call add(bytes, -1)
      endif
      let offset += strlen(nr2char(code))
      call add(bytes, offset)
    endfor
    let segment.bytes = bytes
  endif
  return segment
endfunction

function! ferret#position#index(text, eol) abort
  let index = {'lines': [], 'rows': []}
  " Vim can match an unrepresentable Unicode regexp atom as an empty string.
  let breaks = &encoding ==# 'utf-8' ? '\%#=1\Z\%(\r\|\%u2028\|\%u2029\)' : '\r'
  let physical = ferret#text#lines(a:text)
  let offset = 0
  for i in range(len(physical))
    let text = physical[i]
    if i > 0 && i == len(physical) - 1 && empty(text) && a:eol
      " The byte after a final newline has no separate display row in Vim.
      call add(index.rows, len(index.lines))
      call add(index.lines, s:Segment('', i, strlen(physical[i - 1]) + 1, offset))
      return index
    endif
    call add(index.rows, len(index.lines))
    let start = 0
    while 1
      let [separator, end, next] = matchstrpos(text, breaks, start)
      let chunk = strpart(text, start, (end < 0 ? strlen(text) : end) - start)
      call add(index.lines, s:Segment(chunk, i + 1, start + 1, offset + start))
      " A CR at the end of this row and its following LF form one LSP break.
      if end < 0
        break
      elseif separator ==# "\r" && next == strlen(text) && i + 1 < len(physical)
        let index.lines[-1].crlf = 1
        break
      endif
      let start = next
    endwhile
    let offset += strlen(text) + 1
  endfor
  call add(index.rows, len(index.lines))
  return index
endfunction

function! s:Line(index, line) abort
  if a:line < 0 || a:line >= len(a:index.lines)
    throw 'Ferret: source line is outside the document'
  endif
  return a:index.lines[a:line]
endfunction

function! s:Byte(segment, character) abort
  let byte = has_key(a:segment, 'bytes') ? get(a:segment.bytes, a:character, -1) : a:character
  if a:character < 0 || byte < 0 || byte > a:segment.size
    throw 'Ferret: UTF-16 column is outside the line or splits a character'
  endif
  return byte
endfunction

function! ferret#position#point(index, line, character) abort
  let segment = s:Line(a:index, a:line)
  return [segment.row, segment.col + s:Byte(segment, a:character)]
endfunction

function! ferret#position#offset(index, position) abort
  let segment = s:Line(a:index, a:position.line)
  return segment.offset + s:Byte(segment, a:position.character)
endfunction

function! ferret#position#cursor(index, row, col) abort
  if a:row < 1 || a:row >= len(a:index.rows) || a:col < 1
    throw 'Ferret: cursor is outside the buffer'
  endif
  let line = a:index.rows[a:row - 1]
  " Embedded line separators can create several daemon lines on one Vim row.
  let limit = a:index.rows[a:row]
  while line + 1 < limit && a:index.lines[line + 1].col <= a:col
    let line += 1
  endwhile
  let segment = a:index.lines[line]
  let byte = a:col - segment.col
  if byte == segment.size + 1 && has_key(segment, 'crlf')
    let byte = segment.size
  endif
  let character = has_key(segment, 'bytes') ? index(segment.bytes, byte) : byte
  if byte > segment.size || character < 0
    throw 'Ferret: byte column is outside the line or splits a character'
  endif
  return {'line': line, 'character': character}
endfunction
