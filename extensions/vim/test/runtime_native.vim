execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/runtime_helpers.vim')
runtime plugin/ferret.vim

function! s:Source(name, lines) abort
  call writefile(a:lines, a:name)
  execute 'edit ' . fnameescape(a:name)
  return bufnr()
endfunction

function! s:Throws(Callback, pattern) abort
  try
    call call(a:Callback, [])
    call assert_report('Expected error matching ' . a:pattern)
  catch
    call assert_match(a:pattern, v:exception)
  endtry
endfunction

function! s:Commands() abort
  for name in ['FerretRun', 'FerretCancel', 'FerretRuntimes', 'FerretReload', 'FerretOutput']
    call assert_equal(2, exists(':' . name))
  endfor
  call assert_equal('', maparg('<F5>', 'n'))
  call assert_false(ferret#rpc#running())
  call s:Source('editing only.fql', ['RETURN 1'])
  call assert_false(ferret#rpc#running())
  call assert_equal('ferret', &l:filetype)
endfunction

function! s:SaveAndRun() abort
  set hidden
  let sibling = s:Source('sibling unsaved.fql', ['RETURN 99'])
  call setline(1, 'RETURN 101')
  let source = s:Source("query & (literal) ' file.fql", ['RETURN 1'])
  call setline(1, 'RETURN {"answer": [2, null, true, "2"]}')
  call s:Throws({-> ferret#runtime#start(0, {})}, ':w.*:FerretRun!')
  call assert_equal(['RETURN 1'], readfile(expand('%:p')))
  setlocal readonly
  call s:Throws({-> ferret#runtime#start(1, {})}, 'Could not save')
  call assert_true(&modified)
  setlocal noreadonly
  let run = ferret#runtime#start(1, {})
  call assert_false(&modified)
  call assert_true(getbufvar(sibling, '&modified'))
  call assert_equal(['RETURN 99'], readfile('sibling unsaved.fql'))
  let result = FerretVimTestTerminal(run)
  call assert_equal('completed', result.outcome, string(result))
  call assert_equal({'answer': [2, v:null, v:true, '2']}, json_decode(result.result))
  call assert_equal(source, bufnr())
  FerretOutput
  let scratch = bufnr()
  call assert_equal('nofile', &l:buftype)
  call assert_false(&l:modified)
  call assert_false(&l:modifiable)
  call assert_false(buflisted(scratch))
  call assert_match('Result:', join(getline(1, '$'), "\n"))
  close
  call assert_equal(source, bufnr())
  let next = ferret#runtime#start(0, {})
  call ferret#runtime#event({'event': 'terminal', 'run': run,
        \ 'result': {'outcome': 'failed', 'kind': 'stale'}})
  call assert_equal('completed', FerretVimTestTerminal(next).outcome)
  call assert_equal(-1, bufwinid(scratch))
  enew
  setfiletype ferret
  call s:Throws({-> ferret#runtime#start(1, {})}, 'Save the Ferret buffer')
endfunction

function! s:WriteModifiedAgain() abort
  call s:Source('write hook.fql', ['RETURN 1'])
  call setline(1, 'RETURN 2')
  augroup ferret_test_write
    autocmd!
    autocmd BufWritePost * call setline(1, 'RETURN 3') | setlocal modified
  augroup END
  try
    call s:Throws({-> ferret#runtime#start(1, {})}, 'changed while saving')
    call assert_true(&modified)
    call assert_equal(['RETURN 2'], readfile('write hook.fql'))
  finally
    autocmd! ferret_test_write
  endtry
endfunction

function! s:FailuresAndRecovery() abort
  call s:Source('compile.fql', ['LET input =', 'RETURN 3'])
  let failed = FerretVimTestTerminal(ferret#runtime#start(0, {}))
  call assert_equal('compilation', failed.kind, string(failed))
  call s:Source('runtime.fql', ['RETURN @missing'])
  let failed = FerretVimTestTerminal(ferret#runtime#start(0, {}))
  call assert_equal('runtime', failed.kind, string(failed))
  call assert_match('missing', failed.text)
  call s:Source('recover.fql', ['RETURN null'])
  let result = FerretVimTestTerminal(ferret#runtime#start(0, {}))
  call assert_equal('null', result.result)
endfunction

function! s:CatalogDone(slot, catalog, error) abort
  let a:slot.catalog = a:catalog
  let a:slot.error = a:error
endfunction

function! s:Until(slot) abort
  let start = reltime()
  while !has_key(a:slot, 'error') && reltimefloat(reltime(start)) < 15
    sleep 10m
  endwhile
  return get(a:slot, 'error', 'timed out')
endfunction

function! s:CancellationAndReload() abort
  call s:Source('long.fql', ['WAIT(30s)', 'RETURN true'])
  let target = ferret#runtime#start(0, {})
  call FerretVimTestWait(target, {record -> get(record, 'admitted', 0)})
  call assert_false(&modified)
  let request = {}
  call ferret#runtime#catalog(1, function('s:CatalogDone', [request]))
  call assert_match('Reload blocked', s:Until(request))
  call s:Source('short.fql', ['RETURN 17'])
  let sibling = ferret#runtime#start(0, {})
  call ferret#runtime#cancel_id(target)
  call ferret#runtime#cancel_id(target)
  let result = FerretVimTestTerminal(target)
  call assert_equal('cancelled', result.outcome, string(result))
  call assert_equal('17', FerretVimTestTerminal(sibling).result)
  call ferret#runtime#cancel_id(sibling)
  call assert_equal('completed', FerretVimTestTerminal(sibling).outcome)
endfunction

function! s:Configuration() abort
  let original = copy(g:ferret)
  try
    let g:ferret = 'invalid'
    call s:Source('config.fql', ['RETURN 1'])
    call s:Throws({-> ferret#runtime#start(0, {})}, 'must be a Dictionary')
    let g:ferret = extend(copy(original), {'runtime_config': 'missing ferret settings.json'})
    let request = {}
    call ferret#runtime#catalog(0, function('s:CatalogDone', [request]))
    call assert_match('reload runtimes', s:Until(request))
    let g:ferret = extend(copy(original), {'daemon_path': 'missing ferretd'})
    let request = {}
    call ferret#runtime#catalog(1, function('s:CatalogDone', [request]))
    call assert_match('missing ferretd', s:Until(request))
    call writefile(['{"defaultRuntime":"local","runtimes":[]}'], 'legacy.json')
    let g:ferret = extend(copy(original), {'daemon_path': $EDITORIUM_VIM_CATALOG_PROXY, 'runtime_config': 'legacy.json'})
    let request = {}
    call ferret#runtime#catalog(1, function('s:CatalogDone', [request]))
    call assert_match('requires API 1.4', s:Until(request))
  finally
    let g:ferret = original
    let request = {}
    call ferret#runtime#catalog(1, function('s:CatalogDone', [request]))
    call assert_equal('', s:Until(request))
  endtry
endfunction

function! s:Shutdown() abort
  call assert_equal('', ferret#runtime#shutdown())
  call assert_false(ferret#rpc#running())
endfunction

function! s:BufferDeletion() abort
  call s:Source('deleted buffer.fql', ['WAIT(30s)', 'RETURN true'])
  let run = ferret#runtime#start(0, {})
  call FerretVimTestWait(run, {record -> get(record, 'admitted', 0)})
  bdelete
  let result = FerretVimTestTerminal(run)
  call assert_equal('cancelled', result.outcome, string(result))
endfunction

function! FerretVimRuntimeCases() abort
  let names = ['Commands', 'SaveAndRun', 'WriteModifiedAgain', 'FailuresAndRecovery',
        \ 'CancellationAndReload', 'Configuration', 'BufferDeletion', 'Shutdown']
  return map(names, {_, name -> [name, function('s:' . name)]})
endfunction
