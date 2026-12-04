let s:operations = ['document.open', 'document.create', 'document.close', 'server.status', 'shutdown']

function! s:FileURI(path) abort
  let path = substitute(a:path, '\\', '/', 'g')
  let encoded = ''
  for index in range(strlen(path))
    let byte = strpart(path, index, 1)
    let encoded .= byte =~# '^[a-zA-Z0-9_./:~-]$' ? byte : printf('%%%02X', char2nr(byte))
  endfor
  return (encoded[0] ==# '/' ? 'file://' : 'file:///') . encoded
endfunction

function! s:Snapshot(buffer) abort
  let path = fnamemodify(bufname(a:buffer), ':p')
  let filetype = getbufvar(a:buffer, '&filetype')
  return {'path': path, 'uri': s:FileURI(path), 'handle': string(a:buffer),
        \ 'revision': string(getbufvar(a:buffer, 'changedtick')),
        \ 'language': empty(filetype) ? 'plaintext' : filetype}
endfunction

function! s:Open(method, path) abort
  let path = fnamemodify(a:path, ':p')
  let workspace = fnamemodify($EDITORIUM_WORKSPACE, ':p')
  if stridx(path, workspace) != 0
    throw 'document is outside the attempt workspace: ' . path
  endif
  if a:method ==# 'document.create'
    if getftype(path) !=# ''
      throw 'document already exists: ' . path
    endif
    call mkdir(fnamemodify(path, ':h'), 'p')
    execute 'edit ' . fnameescape(path)
    silent write
  else
    if !filereadable(path)
      throw 'document is unreadable: ' . path
    endif
    execute 'edit ' . fnameescape(path)
  endif
  return s:Snapshot(bufnr())
endfunction

function! s:Dispatch(method, params) abort
  if a:method ==# 'document.open' || a:method ==# 'document.create'
    return s:Open(a:method, a:params.path)
  elseif a:method ==# 'document.close'
    let buffer = str2nr(a:params.handle)
    if !bufloaded(buffer) || string(getbufvar(buffer, 'changedtick')) !=# a:params.revision
      throw 'document is no longer open at the specified revision'
    endif
    let document = s:Snapshot(buffer)
    execute 'bwipeout ' . buffer
    if bufexists(buffer)
      throw 'document remained open: ' . document.path
    endif
    return document
  elseif a:method ==# 'server.status'
    " The static integration owns no language server process.
    return {'pid': 0}
  elseif a:method ==# 'shutdown'
    return {}
  endif
  throw 'unknown Vim conformance operation: ' . a:method
endfunction

try
  let s:channel = ch_open($EDITORIUM_BRIDGE, {'mode': 'nl', 'timeout': 40000, 'drop': 'never'})
  if ch_status(s:channel) !=# 'open'
    throw 'could not connect to the conformance bridge'
  endif
  call ch_sendraw(s:channel, json_encode({'token': $EDITORIUM_TOKEN, 'protocol': 1,
        \ 'editor': 'vim', 'version': string(v:versionlong), 'operations': s:operations}) . "\n")
  while 1
    let s:line = ch_readraw(s:channel)
    if empty(s:line)
      throw 'bridge disconnected or timed out before shutdown'
    endif
    let s:request = json_decode(s:line)
    let s:reply = {'id': s:request.id}
    try
      let s:reply.result = s:Dispatch(s:request.method, s:request.params)
    catch
      let s:reply.error = v:exception . ' at ' . v:throwpoint
    endtry
    call ch_sendraw(s:channel, json_encode(s:reply) . "\n")
    if s:request.method ==# 'shutdown'
      break
    endif
  endwhile
  call ch_close(s:channel)
catch
  echomsg v:exception . ' at ' . v:throwpoint
  cquit
endtry
qa!
