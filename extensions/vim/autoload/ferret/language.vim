scriptencoding utf-8

let s:documents = {}
let s:uris = {}
let s:deliveries = {}
let s:source_pending = 0
let s:source_watch = {}
let s:version = 0
let s:lifetime = 0
let s:insert = 0
let s:omni = {}
let s:omni_timer = 0
let s:stopping = 0
let s:features = {'completion': 'completionProvider', 'hover': 'hoverProvider',
      \ 'signatureHelp': 'signatureHelpProvider', 'definition': 'definitionProvider',
      \ 'documentSymbol': 'documentSymbolProvider', 'formatting': 'documentFormattingProvider'}

function! s:Executable() abort
  let options = get(g:, 'ferret', {})
  if type(options) != v:t_dict || !get(options, 'language_enabled', 1)
    return ''
  endif
  let path = get(options, 'language_server_path', '')
  if type(path) != v:t_string
    return ''
  endif
  return empty(path) ? ferret#rpc#binary('ferretd') : fnamemodify(path, ':p')
endfunction

function! s:Available(path) abort
  return has('job') && has('channel') && has('timers') && !empty(a:path) && executable(a:path)
endfunction

function! s:RequireExecutable() abort
  if !has('job') || !has('channel') || !has('timers')
    throw 'Ferret analysis requires +job, +channel and +timers'
  endif
  let path = s:Executable()
  if empty(path)
    throw 'Ferret analysis is disabled or its configuration is invalid'
  endif
  if !executable(path)
    throw 'Ferret language executable is unavailable: ' . path
          \ . '. Install a runtime ZIP or set g:ferret.language_server_path.'
  endif
endfunction

function! s:Path(buffer) abort
  let info = getbufinfo(a:buffer)
  if empty(info) || getbufvar(a:buffer, '&buftype') !=# '' || getbufvar(a:buffer, '&filetype') !=# 'ferret'
    return ''
  endif
  let path = info[0].name
  if has('win32') && path =~# '^[/\\][/\\]'
    return ''
  endif
  return path
endfunction

function! s:Clear(document) abort
  let a:document.diagnostics = v:null
  let a:document.entries = ferret#presentation#diagnostics(a:document.buffer, {}, [])
  call ferret#presentation#clear_tokens(a:document.buffer)
  call ferret#presentation#dismiss(a:document.buffer)
endfunction

function! s:Invalidate(document) abort
  let pending = a:document.pending
  let a:document.pending = {}
  let a:document.queued = {}
  let a:document.tokens = 0
  let a:document.invalidated = 1
  let a:document.positions = {}
  for id in values(pending)
    call ferret#lsp#cancel(id)
  endfor
  call s:Clear(a:document)
endfunction

function! s:SourceTimeout(generation, timer) abort
  if !s:stopping && !empty(s:deliveries) && get(s:source_watch, 'timer', -1) == a:timer
        \ && a:generation == ferret#lsp#status().generation
    call ferret#lsp#fail('Ferret language server stopped acknowledging document changes')
  endif
endfunction

function! s:WatchSource() abort
  if !empty(s:source_watch)
    call timer_stop(s:source_watch.timer)
    let s:source_watch = {}
  endif
  if !empty(s:deliveries) && !s:stopping
    let s:source_watch = ferret#lsp#watch(function('s:SourceTimeout', [ferret#lsp#status().generation]))
  endif
endfunction

function! s:Delivery(uri) abort
  if !has_key(s:deliveries, a:uri)
    let s:deliveries[a:uri] = {'versions': [], 'closes': []}
  endif
  return s:deliveries[a:uri]
endfunction

function! s:ObservedDelivery(uri, version) abort
  let delivery = get(s:deliveries, a:uri, {})
  if empty(delivery)
    return
  endif
  if a:version == -1 && !empty(delivery.closes)
    " The pinned service acknowledges didClose with an unversioned empty report.
    let through = remove(delivery.closes, 0)
  elseif index(delivery.versions, a:version) >= 0
    let through = a:version
  else
    return
  endif
  let previous = len(delivery.versions)
  " The server can omit reports for snapshots superseded by a later edit.
  call filter(delivery.versions, {_, sent -> sent > through})
  let s:source_pending -= previous - len(delivery.versions)
  if empty(delivery.versions) && empty(delivery.closes)
    call remove(s:deliveries, a:uri)
  endif
  call s:WatchSource()
endfunction

function! s:ResetDeliveries() abort
  let s:deliveries = {}
  let s:source_pending = 0
  call s:WatchSource()
endfunction

function! s:Sync(document) abort
  if empty(ferret#lsp#status().capabilities) || !bufloaded(a:document.buffer)
    return 0
  endif
  let text = ferret#text#source(a:document.buffer)
  let eol = getbufvar(a:document.buffer, '&endofline')
  if a:document.version > 0 && !a:document.invalidated && text ==# a:document.text && eol == a:document.eol
    let a:document.sync_waiting = 0
    let a:document.tick = getbufvar(a:document.buffer, 'changedtick')
    return 1
  endif
  let delivery = get(s:deliveries, a:document.uri, {'versions': []})
  if s:source_pending >= 24 || len(delivery.versions) >= 4
    let a:document.sync_waiting = 1
    return 0
  endif
  let a:document.sync_waiting = 0
  let a:document.tick = getbufvar(a:document.buffer, 'changedtick')
  let a:document.eol = eol
  let previous = a:document.version
  let s:version += 1
  let a:document.version = s:version
  let a:document.invalidated = 0
  let a:document.text = text
  let a:document.positions = ferret#position#index(text, a:document.eol)
  call add(s:Delivery(a:document.uri).versions, s:version)
  let s:source_pending += 1
  if empty(s:source_watch)
    call s:WatchSource()
  endif
  let identity = {'uri': a:document.uri, 'version': s:version}
  try
    if previous == 0
      let identity.languageId = 'ferret'
      let identity.text = text
      call ferret#lsp#notify('textDocument/didOpen', {'textDocument': identity})
    else
      call ferret#lsp#notify('textDocument/didChange', {'textDocument': identity, 'contentChanges': [{'text': text}]})
    endif
  catch
    call ferret#lsp#fail(v:exception)
    return 0
  endtry
  return 1
endfunction

function! s:Flush(buffer, lifetime, timer) abort
  let document = get(s:documents, a:buffer, {})
  if !empty(document) && document.lifetime == a:lifetime
    let document.timer = 0
    call s:Sync(document)
  endif
endfunction

function! ferret#language#track(buffer) abort
  if s:stopping || !bufloaded(a:buffer)
    return
  endif
  let path = s:Path(a:buffer)
  let document = get(s:documents, a:buffer, {})
  if !empty(document) && document.path !=# path
    call ferret#language#detach(a:buffer)
    let document = {}
  endif
  if empty(document)
    let executable = s:Executable()
    if empty(path) || !filereadable(path) || !s:Available(executable)
      return
    endif
    let uri = ferret#text#uri(path)
    if has_key(s:uris, uri)
      return
    endif
    let s:lifetime += 1
    let own_omni = empty(getbufvar(a:buffer, '&omnifunc'))
    let document = {'buffer': a:buffer, 'path': path, 'uri': uri, 'lifetime': s:lifetime,
          \ 'timer': 0, 'version': 0, 'tick': -1, 'text': '', 'pending': {}, 'queued': {}, 'tokens': 0,
          \ 'diagnostics': v:null, 'entries': [], 'own_omni': own_omni, 'eol': -1, 'invalidated': 0, 'sync_waiting': 0}
    let s:documents[a:buffer] = document
    let s:uris[uri] = a:buffer
    if own_omni
      call setbufvar(a:buffer, '&omnifunc', 'ferret#language#omni')
    endif
    call ferret#lsp#start(executable)
  endif
  let tick = getbufvar(a:buffer, 'changedtick')
  let eol = getbufvar(a:buffer, '&endofline')
  if document.version > 0 && !document.invalidated
    if tick == document.tick && eol == document.eol
      return
    endif
    if eol == document.eol && ferret#text#source(a:buffer) ==# document.text
      let document.tick = tick
      return
    endif
    call s:Invalidate(document)
  endif
  if document.timer != 0
    call timer_stop(document.timer)
  endif
  let document.timer = timer_start(120, function('s:Flush', [a:buffer, document.lifetime]))
endfunction

function! ferret#language#detach(buffer) abort
  if !has_key(s:documents, a:buffer)
    return
  endif
  let document = remove(s:documents, a:buffer)
  call remove(s:uris, document.uri)
  if document.timer != 0
    call timer_stop(document.timer)
  endif
  call s:Invalidate(document)
  if document.version > 0 && !empty(ferret#lsp#status().capabilities)
    call add(s:Delivery(document.uri).closes, document.version)
    if empty(s:source_watch)
      call s:WatchSource()
    endif
    try
      call ferret#lsp#notify('textDocument/didClose', {'textDocument': {'uri': document.uri}})
    catch
      call ferret#lsp#fail(v:exception)
    endtry
  endif
  if document.own_omni && bufexists(a:buffer) && getbufvar(a:buffer, '&omnifunc') ==# 'ferret#language#omni'
    call setbufvar(a:buffer, '&omnifunc', '')
  endif
endfunction

function! ferret#language#ready() abort
  for document in values(s:documents)
    call s:Sync(document)
  endfor
endfunction

function! ferret#language#lost() abort
  call s:ResetDeliveries()
  for document in values(s:documents)
    if document.timer != 0
      call timer_stop(document.timer)
      let document.timer = 0
    endif
    let document.version = 0
    call s:Invalidate(document)
  endfor
endfunction

function! ferret#language#stop() abort
  let s:stopping = 1
  if s:omni_timer != 0
    call timer_stop(s:omni_timer)
    let s:omni_timer = 0
  endif
  let s:omni = {}
  try
    for buffer in keys(s:documents)
      call ferret#language#detach(str2nr(buffer))
    endfor
  finally
    call s:ResetDeliveries()
    try
      call ferret#lsp#stop()
    finally
      let s:stopping = 0
    endtry
  endtry
endfunction

function! ferret#language#restart() abort
  try
    call ferret#language#stop()
    call s:RequireExecutable()
    for info in getbufinfo({'bufloaded': 1})
      call ferret#language#track(info.bufnr)
    endfor
  catch
    echomsg v:exception
  endtry
endfunction

function! ferret#language#insert() abort
  let s:insert += 1
endfunction

function! s:Context(document, method) abort
  return {'buffer': a:document.buffer, 'lifetime': a:document.lifetime, 'window': win_getid(),
        \ 'generation': ferret#lsp#status().generation, 'tick': b:changedtick,
        \ 'cursor': getcurpos()[1:2], 'insert': s:insert, 'method': a:method, 'eol': &l:endofline}
endfunction

function! ferret#language#current(context) abort
  let document = get(s:documents, a:context.buffer, {})
  return !empty(document) && document.lifetime == a:context.lifetime
        \ && a:context.generation == ferret#lsp#status().generation && bufnr() == a:context.buffer
        \ && b:changedtick == a:context.tick && &l:endofline == a:context.eol && win_getid() == a:context.window
        \ && (a:context.method ==# 'formatting' || getcurpos()[1:2] == a:context.cursor)
        \ && (a:context.method !=# 'completion' || (a:context.insert == s:insert && mode(1) =~# '^i'))
endfunction

function! s:CurrentDocument(document) abort
  if a:document.invalidated || !bufloaded(a:document.buffer)
    return 0
  endif
  let tick = getbufvar(a:document.buffer, 'changedtick')
  let eol = getbufvar(a:document.buffer, '&endofline')
  if tick != a:document.tick || eol != a:document.eol
    if eol != a:document.eol || ferret#text#source(a:document.buffer) !=# a:document.text
      return 0
    endif
    " Vim can advance changedtick without changing the submitted text.
    let a:document.tick = tick
  endif
  return 1
endfunction

function! ferret#language#publication(params) abort
  let published = get(a:params, 'version', -1)
  call s:ObservedDelivery(a:params.uri, published)
  try
    let document = get(s:documents, get(s:uris, a:params.uri, -1), {})
    if empty(document) || document.version != published || !s:CurrentDocument(document)
      return
    endif
    let document.entries = ferret#presentation#diagnostics(document.buffer, document.positions, a:params.diagnostics)
    let document.diagnostics = a:params.diagnostics
    if has('textprop') && has_key(ferret#lsp#status().capabilities, 'semanticTokensProvider')
      let document.tokens = document.version
      call s:RequestTokens(document)
    endif
  catch
    echomsg v:exception
  finally
    call ferret#language#available()
  endtry
endfunction

function! s:Tokens(buffer, lifetime, version, result, error) abort
  let document = get(s:documents, a:buffer, {})
  if empty(document) || document.lifetime != a:lifetime
    return
  endif
  if has_key(document.pending, 'tokens')
    call remove(document.pending, 'tokens')
  endif
  if a:version == document.version && s:CurrentDocument(document) && empty(a:error)
    let legend = ferret#lsp#status().capabilities.semanticTokensProvider.legend.tokenTypes
    call ferret#presentation#tokens(a:buffer, document.positions, a:result is v:null ? [] : a:result.data, legend)
  endif
endfunction

function! s:RequestTokens(document) abort
  if a:document.tokens == 0 || has_key(a:document.pending, 'tokens')
    return
  endif
  let id = ferret#lsp#request('textDocument/semanticTokens/full', {'textDocument': {'uri': a:document.uri}},
        \ function('s:Tokens', [a:document.buffer, a:document.lifetime, a:document.tokens]))
  if id != 0
    let a:document.pending.tokens = id
    let a:document.tokens = 0
  endif
endfunction

function! ferret#language#available() abort
  if s:stopping || empty(ferret#lsp#status().capabilities)
    return
  endif
  for document in values(s:documents)
    if document.sync_waiting
      call s:Sync(document)
    endif
    if !empty(document.queued)
      let context = document.queued
      let document.queued = {}
      if ferret#language#current(context)
        call s:Request(document, context)
      endif
    endif
    call s:RequestTokens(document)
  endfor
endfunction

function! s:Complete(context, result) abort
  let items = type(a:result) == v:t_dict ? get(a:result, 'items', []) : a:result
  if empty(items) || pumvisible() || index(['', 'omni'], get(complete_info(['mode']), 'mode', '')) < 0
    return
  endif
  let matches = []
  let prefix = tolower(strpart(getline('.'), a:context.start, col('.') - 1 - a:context.start))
  for item in items
    let word = get(item, 'insertText', item.label)
    if stridx(tolower(word), prefix) != 0
      continue
    endif
    let documentation = get(item, 'documentation', '')
    let detail = get(item, 'detail', '')
    if get(item, 'deprecated', 0) || index(get(item, 'tags', []), 1) >= 0
      let detail = empty(detail) ? 'Deprecated' : detail . ' · Deprecated'
    endif
    call add(matches, {'word': word, 'abbr': item.label, 'menu': detail,
          \ 'info': type(documentation) == v:t_dict ? get(documentation, 'value', '') : documentation, 'dup': 1})
  endfor
  if !empty(matches)
    call complete(a:context.start + 1, matches)
  endif
endfunction

function! s:Result(context, result, error) abort
  let document = get(s:documents, a:context.buffer, {})
  let method = a:context.method
  if empty(document) || document.lifetime != a:context.lifetime
    return
  endif
  if has_key(document.pending, method)
    call remove(document.pending, method)
  endif
  if !ferret#language#current(a:context)
    return
  endif
  if !empty(a:error)
    echomsg 'Ferret: ' . a:error
    return
  endif
  try
    if method ==# 'completion'
      call s:Complete(a:context, a:result)
    elseif method ==# 'formatting'
      call ferret#presentation#format(a:context, document.text, a:result)
    elseif method ==# 'definition'
      if a:result is v:null
        echomsg 'Ferret: no definition at the cursor'
      elseif a:result.uri ==# document.uri
        call ferret#presentation#jump(a:context, a:result.range.start)
      endif
    elseif method ==# 'documentSymbol'
      call ferret#presentation#outline(a:context, a:result)
    else
      call ferret#presentation#info(a:context, method, a:result)
    endif
  catch
    echomsg v:exception
  endtry
endfunction

function! s:Request(document, context) abort
  let method = a:context.method
  let capabilities = ferret#lsp#status().capabilities
  if empty(capabilities)
    let a:document.queued = a:context
    return
  endif
  let support = get(capabilities, s:features[method], v:false)
  if support is v:false || support is 0
    echomsg 'Ferret language server does not support ' . method
    return
  endif
  if !s:Sync(a:document)
    let a:document.queued = a:context
    return
  endif
  let a:context.positions = a:document.positions
  let params = {'textDocument': {'uri': a:document.uri}}
  if method ==# 'formatting'
    let params.options = {'tabSize': shiftwidth(), 'insertSpaces': &l:expandtab ? v:true : v:false}
  elseif method !=# 'documentSymbol'
    let [line, col] = a:context.cursor
    let params.position = ferret#position#cursor(a:document.positions, line, col)
  endif
  if has_key(a:document.pending, method)
    call ferret#lsp#cancel(remove(a:document.pending, method))
  endif
  let id = ferret#lsp#request('textDocument/' . method, params, function('s:Result', [a:context]))
  if id == 0
    let a:document.queued = a:context
  else
    let a:document.pending[method] = id
  endif
endfunction

function! ferret#language#action(method, ...) abort
  try
    call ferret#language#track(bufnr())
    let document = get(s:documents, bufnr(), {})
    if empty(document)
      call s:RequireExecutable()
      throw 'Ferret analysis requires a local Ferret file saved at least once'
    endif
    let failure = ferret#lsp#status().failure
    if !empty(failure)
      throw failure . '. Use :FerretLanguageRestart to reconnect.'
    endif
    if a:method ==# 'diagnostics'
      call ferret#presentation#diagnostic_list(document.buffer, document.entries)
      return
    endif
    let context = s:Context(document, a:method)
    if a:method ==# 'completion'
      let context.start = a:1
    endif
    call s:Request(document, context)
  catch
    echomsg v:exception
  endtry
endfunction

function! ferret#language#omni(findstart, base) abort
  if a:findstart
    let prefix = strpart(getline('.'), 0, col('.') - 1)
    " Ferret returns terminal insertText after :: and @. Keep those delimiters.
    let start = strlen(prefix) - strlen(matchstr(prefix, '[[:alnum:]_]*$'))
    let s:omni = {'buffer': bufnr(), 'window': win_getid(), 'insert': s:insert,
          \ 'cursor': getcurpos()[1:2], 'text': ferret#text#source(bufnr()), 'start': start}
    return start
  endif
  if s:omni_timer != 0
    call timer_stop(s:omni_timer)
  endif
  " Vim temporarily removes the base before calling the second omnifunc phase.
  let s:omni_timer = timer_start(0, function('s:CompleteAfterOmni', [s:omni]))
  let s:omni = {}
  return []
endfunction

function! s:CompleteAfterOmni(origin, timer) abort
  let s:omni_timer = 0
  if !empty(a:origin) && mode(1) =~# '^i' && s:insert == a:origin.insert
        \ && bufnr() == a:origin.buffer && win_getid() == a:origin.window
        \ && getcurpos()[1:2] == a:origin.cursor && ferret#text#source(bufnr()) ==# a:origin.text
    call ferret#language#action('completion', a:origin.start)
  endif
endfunction

function! ferret#language#diagnostics(buffer) abort
  let document = get(s:documents, a:buffer, {})
  if empty(document) || document.diagnostics is v:null || !s:CurrentDocument(document)
    return {}
  endif
  return {'diagnostics': copy(document.diagnostics), 'version': document.version}
endfunction

function! ferret#language#busy(buffer, method) abort
  let document = get(s:documents, a:buffer, {})
  return !empty(document) && (has_key(document.pending, a:method)
        \ || get(document.queued, 'method', '') ==# a:method)
endfunction
