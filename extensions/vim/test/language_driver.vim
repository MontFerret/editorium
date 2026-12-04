function! FerretVimPosition(buffer, position) abort
  let text = getbufline(a:buffer, a:position.line + 1)
  return [a:position.line + 1, ferret#text#byte(get(text, 0, ''), a:position.column) + 1]
endfunction

function! FerretVimPoint(buffer, line, column) abort
  let text = getbufline(a:buffer, a:line)
  return {'line': a:line - 1, 'column': ferret#text#character(text[0], a:column - 1)}
endfunction

function! FerretVimWait(Test, label) abort
  let start = reltime()
  while reltimefloat(reltime(start)) < 8
    let result = a:Test()
    if !empty(result)
      return result
    endif
    sleep 5m
  endwhile
  throw 'Vim timed out waiting for ' . a:label . ': ' . execute('messages')
endfunction

function! s:CompleteItems() abort
  return complete_info(['items']).items
endfunction

function! FerretVimObserveCompletion() abort
  try
    let s:candidates = FerretVimWait(function('s:CompleteItems'), 'native completion')
    if !empty(s:label)
      let index = index(map(copy(s:candidates), {_, item -> item.abbr}), s:label)
      if index < 0
        throw 'Vim completion did not offer ' . s:label
      endif
      call feedkeys(repeat("\<C-N>", index + 1) . "\<C-Y>", 'in')
    endif
  catch
    let s:completion_error = v:exception
  endtry
endfunction

function! s:Complete(buffer, position, label) abort
  let [line, col] = FerretVimPosition(a:buffer, a:position)
  call cursor(line, col)
  let mode = col > strlen(getline(line)) ? 'A' : 'i'
  let s:label = a:label
  let s:candidates = []
  let s:completion_error = ''
  let completeopt = &completeopt
  try
    set completeopt=menuone,noinsert,noselect
    inoremap <buffer> <F8> <Cmd>call FerretVimObserveCompletion()<CR>
    call feedkeys(mode . "\<C-X>\<C-O>\<F8>\<Esc>", 'xt')
  finally
    silent! iunmap <buffer> <F8>
    let &completeopt = completeopt
  endtry
  if !empty(s:completion_error)
    throw s:completion_error
  endif
  return {'candidates': map(copy(s:candidates), {_, item -> item.abbr})}
endfunction

function! s:Diagnostics(buffer) abort
  let publication = FerretVimWait({-> ferret#language#diagnostics(a:buffer)}, 'versioned diagnostics')
  let window = win_getid()
  FerretDiagnostics
  let items = getloclist(window)
  lclose
  call win_gotoid(window)
  let diagnostics = []
  let names = {'E': 'error', 'W': 'warning', 'I': 'information', 'H': 'hint'}
  for item in items
    call add(diagnostics, {'message': item.text, 'severity': get(names, item.type, ''),
          \ 'range': {'start': FerretVimPoint(a:buffer, item.lnum, item.col),
          \ 'end': FerretVimPoint(a:buffer, item.end_lnum, item.end_col)}})
  endfor
  return {'diagnostics': diagnostics, 'analysisVersion': publication.version}
endfunction

function! s:Categories(buffer, positions) abort
  let categories = []
  for position in a:positions
    let [line, col] = FerretVimPosition(a:buffer, position)
    let types = prop_list(line, {'bufnr': a:buffer})
    let category = ''
    for type in types
      if type.type =~# '^FerretSemantic' && type.col <= col && col < type.col + type.length
        let category = strpart(type.type, strlen('FerretSemantic'))
        break
      endif
    endfor
    if empty(category)
      return []
    endif
    call add(categories, category ==# 'variable' ? 'identifier' : category)
  endfor
  return categories
endfunction

function! s:Popup(buffer, command) abort
  call ferret#presentation#dismiss(a:buffer)
  let old = popup_list()
  execute a:command
  let ids = FerretVimWait({-> filter(popup_list(), {_, id -> index(old, id) < 0})}, a:command . ' popup')
  return ids[-1]
endfunction

function! s:PopupLines(popup) abort
  return getbufline(winbufnr(a:popup), 1, '$')
endfunction

function! FerretVimLanguage(method, params, buffer) abort
  execute 'buffer ' . a:buffer
  if has_key(a:params, 'position')
    call call('cursor', FerretVimPosition(a:buffer, a:params.position))
  endif
  if a:method ==# 'diagnostics'
    return s:Diagnostics(a:buffer)
  elseif a:method =~# '^completion'
    return s:Complete(a:buffer, a:params.position, get(a:params, 'label', ''))
  elseif a:method ==# 'highlighting'
    return {'categories': FerretVimWait({-> s:Categories(a:buffer, a:params.positions)}, 'applied semantic tokens')}
  elseif a:method ==# 'hover' || a:method ==# 'signature'
    let popup = s:Popup(a:buffer, a:method ==# 'hover' ? 'FerretInfo' : 'FerretSignature')
    let lines = s:PopupLines(popup)
    call popup_close(popup)
    return a:method ==# 'hover' ? {'hover': join(lines, "\n")} : {'signatures': lines}
  elseif a:method ==# 'symbols'
    let popup = s:Popup(a:buffer, 'FerretSymbols')
    let lines = map(s:PopupLines(popup), {_, line -> trim(line)})
    let index = index(lines, a:params.label)
    if index < 0
      throw 'Vim outline did not list ' . a:params.label . ': ' . string(lines)
    endif
    for _ in range(index)
      call popup_filter_menu(popup, 'j')
    endfor
    call popup_filter_menu(popup, "\<CR>")
    return {'symbols': lines, 'target': s:Target(a:buffer)}
  elseif a:method ==# 'definition'
    let before = getcurpos()[1:2]
    FerretDefinition
    call FerretVimWait({-> getcurpos()[1:2] != before}, 'definition navigation')
    return {'target': s:Target(a:buffer)}
  elseif a:method ==# 'format'
    silent setlocal shiftwidth=4
    FerretFormat
    call FerretVimWait({-> !ferret#language#busy(a:buffer, 'formatting')}, 'formatting reply')
    return {}
  endif
  throw 'unknown Vim language operation: ' . a:method
endfunction

function! s:Target(buffer) abort
  return {'path': getbufinfo(a:buffer)[0].name, 'position': FerretVimPoint(a:buffer, line('.'), col('.'))}
endfunction

function! FerretVimLanguageTransition(method, params) abort
  let previous = ferret#lsp#status().pid
  if type(a:params) == v:t_dict && get(a:params, 'pid', previous) != previous
    throw 'Vim language process changed before the requested transition'
  endif
  if a:method ==# 'server.restart'
    FerretLanguageRestart
    return {'pid': previous}
  endif
  let jobs = filter(job_info(), {_, job -> job_info(job).process == previous})
  if len(jobs) != 1
    throw 'Vim language job was not found'
  endif
  call job_stop(jobs[0], 'kill')
  let failure = FerretVimWait({-> ferret#lsp#status().failure}, 'observed language server loss')
  return {'pid': previous, 'failure': failure}
endfunction
