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

" Vim's NFA engine can consume combining marks following a matched newline.
function! ferret#text#lines(text) abort
  return split(a:text, '\%#=1\Z\n', 1)
endfunction

function! ferret#text#parts(text) abort
  let lines = ferret#text#lines(a:text)
  let eol = strpart(a:text, strlen(a:text) - 1) ==# "\n"
  if eol
    call remove(lines, -1)
  endif
  return [empty(lines) ? [''] : lines, eol]
endfunction
