scriptencoding utf-8

let s:lists = {}
let s:popups = {}
let s:semantic = {'namespace': 'Include', 'function': 'Function', 'variable': 'Identifier',
      \ 'parameter': 'Identifier', 'keyword': 'Keyword', 'string': 'String', 'number': 'Number',
      \ 'comment': 'Comment', 'operator': 'Operator'}
let s:severity = ['Error', 'Warning', 'Information', 'Hint']
let s:signs = ['E', 'W', 'I', 'H']

function! s:MarkGroups() abort
  highlight default link FerretDiagnosticError ErrorMsg
  highlight default link FerretDiagnosticWarning WarningMsg
  highlight default link FerretDiagnosticInformation MoreMsg
  highlight default link FerretDiagnosticHint Comment
  for index in range(len(s:severity))
    let name = 'FerretDiagnostic' . s:severity[index]
    call sign_define(name, {'text': s:signs[index], 'texthl': name})
  endfor
endfunction

function! s:Point(lines, position) abort
  let row = a:position.line
  if row == len(a:lines) && a:position.character == 0
    return [row, strlen(a:lines[-1]) + 1]
  endif
  if row < 0 || row >= len(a:lines)
    throw 'Ferret: diagnostic position is outside the buffer'
  endif
  return [row + 1, ferret#text#byte(a:lines[row], a:position.character) + 1]
endfunction

function! s:ListRevision(window, id) abort
  let value = getloclist(a:window, {'id': a:id, 'changedtick': 0})
  return get(value, 'id', 0) == a:id ? get(value, 'changedtick', -1) : -1
endfunction

function! s:UpdateLists(buffer, entries) abort
  for [window, lists] in items(copy(s:lists))
    let winid = str2nr(window)
    if empty(getwininfo(winid))
      call remove(s:lists, window)
      continue
    endif
    for [id, owned] in items(copy(lists))
      let listid = str2nr(id)
      if s:ListRevision(winid, listid) != owned.tick
        call remove(lists, id)
      elseif owned.buffer == a:buffer
        call setloclist(winid, [], 'r', {'id': listid, 'items': a:entries})
        let owned.tick = s:ListRevision(winid, listid)
      endif
    endfor
    if empty(lists)
      call remove(s:lists, window)
    endif
  endfor
endfunction

function! ferret#presentation#diagnostics(buffer, diagnostics) abort
  if exists('*sign_unplace')
    call sign_unplace('ferret-diagnostics', {'buffer': a:buffer})
  endif
  let entries = []
  if !empty(a:diagnostics)
    let lines = getbufline(a:buffer, 1, '$')
    if exists('*sign_place')
      call s:MarkGroups()
    endif
    for diagnostic in a:diagnostics
      let [lnum, col] = s:Point(lines, diagnostic.range.start)
      let [end_lnum, end_col] = s:Point(lines, diagnostic.range.end)
      let severity = get(diagnostic, 'severity', 0)
      let type = get(s:signs, severity > 0 ? severity - 1 : 4, '')
      call add(entries, {'bufnr': a:buffer, 'lnum': lnum, 'col': col, 'end_lnum': end_lnum,
            \ 'end_col': end_col, 'type': type, 'text': diagnostic.message})
      if !empty(type) && exists('*sign_place')
        call sign_place(0, 'ferret-diagnostics', 'FerretDiagnostic' . s:severity[severity - 1],
              \ a:buffer, {'lnum': lnum, 'priority': 24 - severity})
      endif
    endfor
  endif
  call s:UpdateLists(a:buffer, entries)
  return entries
endfunction

function! ferret#presentation#diagnostic_list(buffer, entries) abort
  let window = win_getid()
  let title = 'Ferret diagnostics — ' . fnamemodify(bufname(a:buffer), ':t')
  if !has_key(s:lists, window)
    let s:lists[window] = {}
  endif
  let listid = getloclist(0, {'id': 0}).id
  let owned = get(s:lists[window], listid, {})
  if get(owned, 'buffer', -1) == a:buffer && s:ListRevision(window, listid) == owned.tick
    call setloclist(0, [], 'r', {'id': listid, 'items': a:entries, 'title': title})
  else
    call setloclist(0, [], ' ', {'items': a:entries, 'title': title})
    let listid = getloclist(0, {'id': 0}).id
  endif
  let s:lists[window][listid] = {'buffer': a:buffer, 'tick': s:ListRevision(window, listid)}
  lopen
endfunction

function! s:Property(kind) abort
  return 'FerretSemantic' . a:kind
endfunction

function! ferret#presentation#clear_tokens(buffer) abort
  if has('textprop') && bufloaded(a:buffer)
    let types = filter(prop_type_list({'bufnr': a:buffer}), {_, t -> t =~# '^FerretSemantic'})
    if !empty(types)
      call prop_remove({'bufnr': a:buffer, 'types': types, 'all': 1})
    endif
  endif
endfunction

function! ferret#presentation#tokens(buffer, data, legend) abort
  if !has('textprop')
    return
  endif
  if empty(a:data)
    call ferret#presentation#clear_tokens(a:buffer)
    return
  endif
  if len(a:data) % 5 != 0
    throw 'Ferret: invalid semantic token data'
  endif
  let lines = getbufline(a:buffer, 1, '$')
  let grouped = {}
  let lnum = 1
  let character = 0
  for index in range(0, len(a:data) - 5, 5)
    let [delta, start, length, kind; _] = a:data[index : index + 4]
    let lnum += delta
    let character = delta == 0 ? character + start : start
    let name = get(a:legend, kind, '')
    if has_key(s:semantic, name) && length > 0
      let line = lines[lnum - 1]
      let first = ferret#text#byte(line, character) + 1
      let last = ferret#text#byte(line, character + length) + 1
      if !has_key(grouped, name)
        let grouped[name] = []
      endif
      call add(grouped[name], [lnum, first, lnum, last])
    endif
  endfor
  call ferret#presentation#clear_tokens(a:buffer)
  for [name, positions] in items(grouped)
    let type = s:Property(name)
    let options = {'bufnr': a:buffer, 'type': type}
    if empty(prop_type_get(type, {'bufnr': a:buffer}))
      execute 'highlight default link ' . type . ' ' . s:semantic[name]
      call prop_type_add(type, {'bufnr': a:buffer, 'highlight': type, 'combine': 1})
    endif
    call prop_add_list(options, positions)
  endfor
endfunction

function! ferret#presentation#colors() abort
  for [name, target] in items(s:semantic)
    execute 'highlight default link ' . s:Property(name) . ' ' . target
  endfor
  if exists('*sign_define')
    call s:MarkGroups()
  endif
endfunction

function! ferret#presentation#dismiss(buffer) abort
  if has_key(s:popups, a:buffer)
    let popup = remove(s:popups, a:buffer)
    if exists('*popup_close')
      call popup_close(popup)
    endif
  endif
endfunction

function! s:Markup(value) abort
  if type(a:value) == v:t_dict
    return get(a:value, 'value', '')
  elseif type(a:value) == v:t_list
    return join(map(copy(a:value), {_, v -> s:Markup(v)}), "\n\n")
  endif
  return type(a:value) == v:t_string ? a:value : ''
endfunction

function! s:Signature(result) abort
  let parts = []
  let active = get(a:result, 'activeSignature', 0)
  let parameter = get(a:result, 'activeParameter', 0)
  let signatures = get(a:result, 'signatures', [])
  for i in range(len(signatures))
    let signature = signatures[i]
    let label = signature.label
    if i == active
      let value = get(get(get(signature, 'parameters', []), get(signature, 'activeParameter', parameter), {}), 'label', '')
      if type(value) == v:t_string && !empty(value)
        let label .= "\nActive parameter: " . value
      endif
    endif
    call add(parts, label . "\n" . s:Markup(get(signature, 'documentation', '')))
  endfor
  return join(parts, "\n\n")
endfunction

function! ferret#presentation#info(context, method, result) abort
  let text = a:result is v:null ? '' : a:method ==# 'hover' ? s:Markup(a:result.contents) : s:Signature(a:result)
  if empty(text)
    echomsg 'Ferret: no information at the cursor'
    return
  endif
  call ferret#presentation#dismiss(a:context.buffer)
  if exists('*popup_atcursor')
    let s:popups[a:context.buffer] = popup_atcursor(split(text, "\n", 1),
          \ {'padding': [0, 1, 0, 1], 'maxheight': 20, 'wrap': 1, 'border': [], 'mapping': 0})
  else
    echo text
  endif
endfunction

function! ferret#presentation#jump(context, position) abort
  let line = getbufline(a:context.buffer, a:position.line + 1)
  if !empty(line)
    let col = ferret#text#byte(line[0], a:position.character) + 1
    normal! m'
    call cursor(a:position.line + 1, col)
    normal! zv
  endif
endfunction

function! s:Symbols(symbols, depth, labels, points) abort
  for symbol in a:symbols
    call add(a:labels, repeat('  ', a:depth) . symbol.name)
    call add(a:points, symbol.selectionRange.start)
    call s:Symbols(get(symbol, 'children', []), a:depth + 1, a:labels, a:points)
  endfor
endfunction

function! s:Choose(context, points, popup, choice) abort
  if get(s:popups, a:context.buffer, 0) == a:popup
    call remove(s:popups, a:context.buffer)
  endif
  if a:choice > 0 && a:choice <= len(a:points) && ferret#language#current(a:context)
    call ferret#presentation#jump(a:context, a:points[a:choice - 1])
  endif
endfunction

function! ferret#presentation#outline(context, result) abort
  let labels = []
  let points = []
  call s:Symbols(a:result is v:null ? [] : a:result, 0, labels, points)
  if empty(labels)
    echomsg 'Ferret: no document symbols'
    return
  endif
  call ferret#presentation#dismiss(a:context.buffer)
  if exists('*popup_menu')
    let s:popups[a:context.buffer] = popup_menu(labels, {'title': 'Ferret symbols',
          \ 'callback': function('s:Choose', [a:context, points]), 'mapping': 0})
  else
    let choice = inputlist(['Ferret symbols'] + map(copy(labels), {i, v -> (i + 1) . '. ' . v}))
    call s:Choose(a:context, points, 0, choice)
  endif
endfunction

function! ferret#presentation#format(context, text, edits) abort
  if empty(a:edits)
    return
  endif
  let text = a:text
  let last = strlen(text)
  for edit in reverse(copy(a:edits))
    let start = ferret#text#offset(a:text, edit.range.start)
    let end = ferret#text#offset(a:text, edit.range.end)
    if start > end || end > last
      throw 'Ferret: formatting returned overlapping or unordered edits'
    endif
    let text = strpart(text, 0, start) . edit.newText . strpart(text, end)
    let last = start
  endfor
  if text ==# a:text
    return
  endif
  if !&l:modifiable
    throw 'Ferret: the buffer is not modifiable'
  endif
  let [lines, eol] = ferret#text#parts(text)
  let view = winsaveview()
  try
    " Start a new undo block even when the command was invoked from a script.
    let &l:undolevels = &l:undolevels
    call setline(1, lines)
    if line('$') > len(lines)
      undojoin
      call deletebufline(a:context.buffer, len(lines) + 1, '$')
    endif
    let &l:endofline = eol
  finally
    call winrestview(view)
  endtry
  call ferret#language#track(a:context.buffer)
endfunction
