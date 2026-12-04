" Vim columns count bytes. The Ferret LSP uses zero-based UTF-16 positions.
function! ferret#text#uri(path) abort
  let path = has('win32') ? substitute(a:path, '\\', '/', 'g') : a:path
  let path = &encoding ==# 'utf-8' ? path : iconv(path, &encoding, 'utf-8')
  let prefix = path =~# '^/' ? 'file://' : 'file:///'
  let encoded = []
  for index in range(strlen(path))
    let byte = strpart(path, index, 1)
    call add(encoded, byte =~# '^[a-zA-Z0-9_./:~-]$' ? byte : printf('%%%02X', char2nr(byte)))
  endfor
  return prefix . join(encoded, '')
endfunction

function! ferret#text#source(buffer) abort
  let lines = getbufline(a:buffer, 1, '$')
  if empty(lines) || (lines ==# [''] && !getbufvar(a:buffer, '&modified')
        \ && getfsize(getbufinfo(a:buffer)[0].name) == 0)
    return ''
  endif
  return join(lines, "\n") . (getbufvar(a:buffer, '&endofline') ? "\n" : '')
endfunction

function! ferret#text#character(line, byte) abort
  if a:byte < 0 || a:byte > strlen(a:line)
    throw 'Ferret: invalid byte column'
  endif
  let character = 0
  let prefix = str2list(strpart(a:line, 0, a:byte))
  if byteidxcomp(a:line, len(prefix)) != a:byte
    throw 'Ferret: byte column splits a character'
  endif
  for codepoint in prefix
    let character += codepoint > 0xffff ? 2 : 1
  endfor
  return character
endfunction

function! ferret#text#byte(line, character) abort
  let remaining = a:character
  let index = 0
  for codepoint in str2list(a:line)
    if remaining <= 0
      break
    endif
    let remaining -= codepoint > 0xffff ? 2 : 1
    let index += 1
  endfor
  if remaining != 0
    throw 'Ferret: UTF-16 column is outside the line or splits a character'
  endif
  return byteidxcomp(a:line, index)
endfunction

function! ferret#text#offset(text, position) abort
  let lines = split(a:text, "\n", 1)
  let line = a:position.line
  if line < 0 || line >= len(lines)
    throw 'Ferret: source line is outside the document'
  endif
  let start = line == 0 ? 0 : strlen(join(lines[: line - 1], "\n")) + 1
  return start + ferret#text#byte(lines[line], a:position.character)
endfunction

function! ferret#text#parts(text) abort
  let lines = split(a:text, "\n", 1)
  let eol = a:text =~# "\n$"
  if eol
    call remove(lines, -1)
  endif
  return [empty(lines) ? [''] : lines, eol]
endfunction
