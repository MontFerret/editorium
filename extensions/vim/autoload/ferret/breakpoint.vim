let s:points = {}
let s:loaded = 0
let s:next = 0
let s:bound = {}

function! ferret#breakpoint#colors() abort
  highlight default link FerretBreakpointPending Comment
  highlight default link FerretBreakpointVerified Special
  highlight default link FerretBreakpointDisabled NonText
  highlight default link FerretDebugPosition Statement
  for [name, glyph] in [['Pending', '?'], ['Verified', 'B'], ['Disabled', '-']]
    call sign_define('FerretBreakpoint' . name, {'text': glyph, 'texthl': 'FerretBreakpoint' . name})
  endfor
  call sign_define('FerretDebugPosition', {'text': '->', 'texthl': 'FerretDebugPosition'})
endfunction

function! ferret#breakpoint#path(path) abort
  return simplify(resolve(fnamemodify(a:path, ':p')))
endfunction

function! ferret#breakpoint#source(buffer) abort
  let name = getbufinfo(a:buffer)[0].name
  let path = ferret#breakpoint#path(name)
  call setbufvar(a:buffer, 'ferret_breakpoint_path', path)
  return path
endfunction

function! s:Load() abort
  if s:loaded | return | endif
  let s:loaded = 1
  call ferret#breakpoint#colors()
  let saved = json_decode(get(g:, 'FERRET_BREAKPOINTS', '{}'))
  for [path, rows] in items(saved)
    for row in rows
      call s:Add(path, row.line, row.enabled)
    endfor
  endfor
endfunction

function! s:Add(path, line, enabled) abort
  let s:next += 1
  if !has_key(s:points, a:path) | let s:points[a:path] = [] | endif
  call add(s:points[a:path], {'line': a:line, 'enabled': a:enabled, 'id': s:next})
endfunction

function! s:Draw(path, buffer) abort
  if a:buffer <= 0 || !bufloaded(a:buffer) | return | endif
  call sign_unplace('FerretBreakpoints', {'buffer': a:buffer})
  for row in get(s:points, a:path, [])
    let verified = get(get(get(s:bound, a:path, {}), row.line, {}), 'verified', 0)
    let state = !row.enabled ? 'Disabled' : verified ? 'Verified' : 'Pending'
    call sign_place(row.id, 'FerretBreakpoints', 'FerretBreakpoint' . state, a:buffer, {'lnum': row.line, 'priority': 12})
  endfor
endfunction

function! s:Buffers(path) abort
  " A resolved junction path need not be a name Vim associates with bufnr().
  " Draw in the loaded buffers which registered this source identity.
  return filter(getbufinfo({'bufloaded': 1}), {_, b -> get(b.variables, 'ferret_breakpoint_path', '') ==# a:path})
endfunction

function! s:DrawPath(path) abort
  for buffer in s:Buffers(a:path)
    call s:Draw(a:path, buffer.bufnr)
  endfor
endfunction

function! ferret#breakpoint#restore(buffer) abort
  call s:Load()
  call s:Draw(ferret#breakpoint#source(a:buffer), a:buffer)
endfunction

function! s:Changed(path) abort
  let g:FERRET_BREAKPOINTS = json_encode(s:points)
  let s:bound[a:path] = {}
  call s:DrawPath(a:path)
  if exists('*ferret#debug#breakpoints') | call ferret#debug#breakpoints(a:path) | endif
endfunction

function! ferret#breakpoint#capture(buffer) abort
  let path = ferret#breakpoint#source(a:buffer)
  if !has_key(s:points, path) | return | endif
  let positions = {}
  for sign in sign_getplaced(a:buffer, {'group': 'FerretBreakpoints'})[0].signs
    let positions[sign.id] = sign.lnum
  endfor
  let changed = 0
  for row in s:points[path]
    let line = get(positions, row.id, row.line)
    if line != row.line | let row.line = line | let changed = 1 | endif
  endfor
  if changed | call s:Changed(path) | endif
endfunction

function! ferret#breakpoint#toggle() abort
  call s:Load()
  if &filetype !=# 'ferret' || empty(expand('%:p')) | throw 'Choose a named Ferret source buffer' | endif
  let path = ferret#breakpoint#source(bufnr())
  call ferret#breakpoint#capture(bufnr())
  let rows = get(s:points, path, [])
  let previous = len(rows)
  call filter(rows, {_, r -> r.line != line('.')})
  if previous == len(rows)
    call s:Add(path, line('.'), 1)
  elseif empty(rows)
    call remove(s:points, path)
  endif
  call s:Changed(path)
endfunction

function! ferret#breakpoint#clear() abort
  call s:Load()
  for path in keys(s:points)
    call remove(s:points, path)
    call s:Changed(path)
  endfor
endfunction

function! ferret#breakpoint#definitions() abort
  call s:Load()
  let result = {}
  for [path, rows] in items(s:points)
    let lines = map(filter(deepcopy(rows), {_, r -> r.enabled}), {_, r -> r.line})
    if !empty(lines) | let result[path] = lines | endif
  endfor
  return result
endfunction

function! ferret#breakpoint#confirm(path, bindings) abort
  let s:bound[a:path] = a:bindings
  call s:DrawPath(a:path)
endfunction

function! ferret#breakpoint#list() abort
  call s:Load()
  let rows = []
  for [path, points] in items(s:points)
    let buffers = s:Buffers(path)
    let location = empty(buffers) ? {'filename':path} : {'bufnr':buffers[0].bufnr}
    for point in points
      let b = get(get(s:bound, path, {}), point.line, {})
      let label = !point.enabled ? 'disabled' : get(b, 'verified', 0) ? 'verified at line ' . get(b, 'line', point.line) : get(b, 'message', 'unverified')
      call add(rows, extend(copy(location), {'lnum': point.line, 'text': label}))
    endfor
  endfor
  call setloclist(0, [], ' ', {'title': 'Ferret breakpoints', 'items': rows})
  lopen
  if empty(maparg('t', 'n'))
    nnoremap <silent><buffer> t <Cmd>call ferret#breakpoint#enable()<CR>
    autocmd ferret_debug BufWinLeave <buffer> ++once call ferret#breakpoint#unmap()
  endif
endfunction

function! ferret#breakpoint#unmap() abort
  if maparg('t','n') ==# '<Cmd>call ferret#breakpoint#enable()<CR>'
    silent! nunmap <buffer> t
  endif
endfunction

function! ferret#breakpoint#enable() abort
  if getloclist(0, {'title': 0}).title !=# 'Ferret breakpoints' | return | endif
  let entry = get(getloclist(0), line('.')-1, {})
  if empty(entry) | return | endif
  let path = ferret#breakpoint#path(bufname(entry.bufnr))
  for r in get(s:points, path, [])
    if r.line == entry.lnum | let r.enabled = !r.enabled | endif
  endfor
  call s:Changed(path)
  lclose
  call ferret#breakpoint#list()
endfunction
