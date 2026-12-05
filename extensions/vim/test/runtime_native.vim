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

function! s:ReloadCatalog() abort
  let request = {}
  call ferret#runtime#catalog(1, function('s:CatalogDone', [request]))
  call assert_equal('', s:Until(request))
  call assert_equal('local', get(request.catalog, 'default', ''))
endfunction

function! s:UseWarningDaemon() abort
  let config = 'retire-warning.json'
  call writefile(['{"defaultRuntime":"local","runtimes":[]}'], config)
  let g:ferret = extend(copy(g:ferret), {'daemon_path': $EDITORIUM_VIM_CATALOG_PROXY, 'runtime_config': config})
  call s:ReloadCatalog()
endfunction

function! s:ReloadAfterDaemonExit() abort
  let original = copy(g:ferret)
  try
    call s:UseWarningDaemon()
  finally
    let g:ferret = original
  endtry
  call s:ReloadCatalog()
  call FerretVimWait({-> execute('messages') =~# 'fixture could not release previous Wire runtime'}, 'previous daemon diagnostic')
endfunction

function! s:Shutdown() abort
  call s:UseWarningDaemon()
  call assert_match('Ferret bridge cleanup failed', ferret#runtime#shutdown())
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

function! s:OutputCancellation() abort
  let source = s:Source('first output.fql', ['RETURN 1'])
  call assert_equal('1', FerretVimTestTerminal(ferret#runtime#start(0, {})).result)
  FerretOutput
  let scratch = bufnr()
  execute 'bdelete ' . source
  call s:Source('second output.fql', ['WAIT(500ms)', 'RETURN 2'])
  let sibling = ferret#runtime#start(0, {})
  execute 'buffer ' . scratch
  call assert_match('No active Ferret run for this buffer', execute('FerretCancel'))
  call assert_equal('2', FerretVimTestTerminal(sibling).result)
endfunction

function! s:IntegerBindings() abort
  call s:Source('integer.fql', ['RETURN @v'])
  for number in [9007199254740991, 9007199254740992, 9007199254740994]
    let run = ferret#runtime#start(0, {'parameters': {'v': number}})
    call assert_equal(number, float2nr(str2float(FerretVimTestTerminal(run).result)))
  endfor
  for value in [9007199254740993, {'nested': [-9007199254740993]}]
    let run = ferret#runtime#start(0, {'parameters': {'v': value}})
    let result = FerretVimTestTerminal(run)
    call assert_equal('configuration', result.kind)
    let path = type(value) == v:t_dict ? 'parameters["v"]["nested"][0]' : 'parameters["v"]'
    call assert_equal(0, stridx(result.text, path . ': integer '))
    call assert_false(ferret#runtime#observation(run).admitted)
  endfor
endfunction

function! s:SnapshotFiles() abort
  return glob(fnamemodify(tempname(), ':h') . '/*/ferret-saved-source', 0, 1)
endfunction

function! s:SavedRevision() abort
  let original = copy(g:ferret)
  let config = getcwd() . '/held-discovery.json'
  let gate = config . '.hold'
  let baseline = s:SnapshotFiles()
  try
    call writefile(['{"defaultRuntime":"local","runtimes":[]}'], config)
    let g:ferret = extend(copy(original), {'daemon_path': $EDITORIUM_VIM_CATALOG_PROXY, 'runtime_config': config})
    let ready = {}
    call ferret#runtime#catalog(1, function('s:CatalogDone', [ready]))
    call assert_equal('', s:Until(ready))
    call s:Source('revision.fql', ['RETURN 0'])
    call setline(1, 'RETURN 1')
    call writefile([], gate)
    let held = {}
    call ferret#runtime#catalog(0, function('s:CatalogDone', [held]))
    let run = ferret#runtime#start(1, {})
    call assert_equal(['RETURN 1'], readfile('revision.fql'))
    call setline(1, 'RETURN 2')
    write
    call delete(gate)
    let result = FerretVimTestTerminal(run)
    call assert_equal('configuration', result.kind)
    call assert_match('saved source changed', result.text)
    call assert_equal(baseline, s:SnapshotFiles())

    " Kill the bridge with a second snapshot waiting behind discovery.
    call writefile([], gate)
    let held = {}
    call ferret#runtime#catalog(0, function('s:CatalogDone', [held]))
    let run = ferret#runtime#start(0, {})
    call assert_equal(len(baseline) + 1, len(s:SnapshotFiles()))
    let pid = ferret#rpc#pid()
    let jobs = filter(job_info(), {_, job -> job_info(job).process == pid})
    call job_stop(jobs[0], 'kill')
    call assert_equal('failed', FerretVimTestTerminal(run).outcome)
    call assert_equal(baseline, s:SnapshotFiles())
  finally
    call delete(gate)
    let g:ferret = original
  endtry
  call assert_equal('2', FerretVimTestTerminal(ferret#runtime#start(0, {})).result)
  " Send failure must also release the snapshot.
  call s:Throws({-> ferret#runtime#start(0, {'parameters': {'v': repeat('x', 1048576)}})}, 'message limit')
  call assert_equal(baseline, s:SnapshotFiles())
  " CRLF, no final newline, and more bytes than one bridge frame permits.
  call writefile(['//' . repeat('x', 1048576) . "\r", 'RETURN 3'], 'large.fql', 'b')
  edit large.fql
  call assert_equal('3', FerretVimTestTerminal(ferret#runtime#start(0, {})).result)
endfunction

function! FerretVimRuntimeCases() abort
  let names = ['Commands', 'SaveAndRun', 'WriteModifiedAgain', 'FailuresAndRecovery',
        \ 'CancellationAndReload', 'Configuration', 'BufferDeletion', 'OutputCancellation',
        \ 'IntegerBindings', 'SavedRevision', 'ReloadAfterDaemonExit', 'Shutdown']
  return map(names, {_, name -> [name, function('s:' . name)]})
endfunction
