scriptencoding utf-8
execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/language_driver.vim')

function! s:Open(name, source) abort
  call writefile([a:source], a:name)
  execute 'edit ' . fnameescape(a:name)
  return bufnr()
endfunction

function! s:Edit(text) abort
  let [lines, eol] = ferret#text#parts(a:text)
  let &l:undolevels = &l:undolevels
  call setline(1, lines)
  if line('$') > len(lines)
    undojoin
    call deletebufline(bufnr(), len(lines) + 1, '$')
  endif
  let &l:endofline = eol
  doautocmd TextChanged
endfunction

function! s:LanguageDiagnostics() abort
  let source = s:Open('résumé #%.fql', 'return true')
  let sibling = s:Open('independent.fql', 'return )')
  let invalid = FerretVimLanguage('diagnostics', {}, sibling)
  execute 'buffer ' . source
  call setloclist(0, [{'bufnr': source, 'lnum': 1, 'text': 'unrelated location'}], ' ')
  let user_list = getloclist(0, {'id': 0}).id
  call sign_define('UnrelatedFerretTest', {'text': 'U'})
  call sign_place(15, 'unrelated-group', 'UnrelatedFerretTest', source, {'lnum': 1})
  let &l:omnifunc = 'CustomCompletion'
  call s:Edit('return ["🙂", )]')
  let report = FerretVimLanguage('diagnostics', {}, source)
  call assert_equal({'line': 0, 'column': 14}, report.diagnostics[0].range.start)
  call assert_equal({'line': 0, 'column': 15}, report.diagnostics[0].range.end)
  call assert_equal('error', report.diagnostics[0].severity)
  call assert_equal('unrelated location', getloclist(0, {'id': user_list, 'items': 0}).items[0].text)
  let ferret_list = getloclist(0, {'id': 0}).id
  call assert_equal(['return true'], readfile('résumé #%.fql'))
  call cursor(1, 1)
  lfirst
  call assert_equal([1, 17], getcurpos()[1:2])
  call FerretVimLanguage('diagnostics', {}, sibling)
  execute 'buffer ' . source
  call s:Edit('return 1')
  call s:Edit('return 12')
  call s:Edit('return 123')
  call assert_equal([], FerretVimLanguage('diagnostics', {}, source).diagnostics)
  call assert_equal([], getloclist(0, {'id': ferret_list, 'items': 0}).items)
  call assert_equal(invalid, FerretVimLanguage('diagnostics', {}, sibling))
  execute 'buffer ' . source
  call assert_equal(1, len(sign_getplaced(source, {'group': 'unrelated-group'})[0].signs))
  call assert_equal([], sign_getplaced(source, {'group': 'ferret-diagnostics'})[0].signs)
  call assert_equal('CustomCompletion', &l:omnifunc)
  call s:Edit('return )')
  call s:Edit('return 123')
  call assert_equal([], FerretVimLanguage('diagnostics', {}, source).diagnostics)
  let replaced = getloclist(0, {'id': 0}).id
  call setloclist(0, [{'bufnr': source, 'lnum': 1, 'text': 'unrelated replacement'}], 'r')
  call s:Edit('return )')
  call FerretVimWait({-> ferret#language#diagnostics(source)}, 'diagnostics with a replaced location list')
  call assert_equal('unrelated replacement', getloclist(0, {'id': replaced, 'items': 0}).items[0].text)
endfunction

function! s:AwaitDefaultCompletion() abort
  call FerretVimWait({-> complete_info(['items']).items}, 'default completion')
endfunction

function! s:LanguageInteractions() abort
  let source = s:Open('insight.fql', 'return true')
  call FerretVimLanguage('diagnostics', {}, source)
  call s:Edit('retu')
  let previous = &completeopt
  try
    set completeopt=menu,preview
    inoremap <buffer> <F9> <Cmd>call <SID>AwaitDefaultCompletion()<CR>
    call feedkeys("A\<C-X>\<C-O>\<F9>\<C-Y>\<Esc>", 'xt')
    call assert_equal('return', getline(1))
  finally
    silent! iunmap <buffer> <F9>
    let &completeopt = previous
  endtry
  call s:Edit('return ["🙂", math::ab]')
  let result = FerretVimLanguage('completion.accept', {'position': {'line': 0, 'column': 22}, 'label': 'math::abs'}, source)
  call assert_true(index(result.candidates, 'math::abs') >= 0)
  call assert_equal('return ["🙂", math::abs]', getline(1))
  call s:Edit('return math::abs(-1)')
  let hover = FerretVimLanguage('hover', {'position': {'line': 0, 'column': 13}}, source).hover
  call assert_match('math::abs(number:', hover)
  call assert_match('absolute', hover)
  call assert_match('Returns', hover)
  let labels = FerretVimLanguage('signature', {'position': {'line': 0, 'column': 17}}, source).signatures
  call assert_match('math::abs(number:', join(labels, "\n"))
  call s:Edit("func revised(argument) => argument\nreturn revised(1)")
  let target = FerretVimLanguage('symbols', {'label': 'revised'}, source)
  call assert_equal({'line': 0, 'column': 5}, target.target.position)
  call assert_equal(['revised', 'argument'], target.symbols)
  highlight link FerretSemantickeyword Todo
  call ferret#presentation#colors()
  call FerretVimLanguage('highlighting', {'positions': [{'line': 0, 'column': 0}]}, source)
  call assert_equal(hlID('Todo'), synIDtrans(hlID('FerretSemantickeyword')))
  call assert_equal('ferretKeyword', synIDattr(synID(1, 1, 1), 'name'))
  call s:Edit('RETURN {a:1}')
  call FerretVimLanguage('format', {}, source)
  call assert_equal('return { a: 1 }', getline(1))
  call assert_equal(['return true'], readfile('insight.fql'))
  silent undo
  call assert_equal('RETURN {a:1}', getline(1))
  silent undo
  call assert_equal('func revised(argument) => argument', getline(1))
  highlight clear FerretSemantickeyword
endfunction

function! s:LanguagePositions() abort
  let buffer = s:Open('coordinates.fql', 'return true')
  for separator in ["\u2028", "\u2029", "\r"]
    call s:Edit('let v = "first' . separator . "second\"\nreturn )")
    let result = FerretVimLanguage('diagnostics', {}, buffer)
    call assert_equal({'line': 1, 'column': 7}, result.diagnostics[0].range.start)
    let item = getloclist(0)[0]
    call assert_equal([2, 8, 2, 9], [item.lnum, item.col, item.end_lnum, item.end_col])
  endfor

  " A real cursor request and its result both cross a logical line separator.
  call s:Edit("let prefix = \"one\u2028two\"\nfunc revised(x) => x\nreturn revised(1)")
  let target = FerretVimLanguage('definition', {'position': {'line': 2, 'column': 9}}, buffer)
  call assert_equal({'line': 1, 'column': 5}, target.target.position)
  call s:Edit("LET prefix=\"one\u2028two\"\nRETURN {a:1}")
  call FerretVimLanguage('format', {}, buffer)
  call assert_equal('return { a: 1 }', getline('$'))
  silent undo
  call assert_equal('RETURN {a:1}', getline('$'))

  let engine = &regexpengine
  try
    set regexpengine=2
    for separator in ["\n", "\r", "\u2028", "\u2029"]
      let text = 'a' . separator . "\u0301b"
      let positions = ferret#position#index(text, 0)
      let expected = separator ==# "\n" ? [2, 3] : [1, strlen(text)]
      call assert_equal(expected, ferret#position#point(positions, 1, 1))
      call assert_equal({'line': 1, 'character': 1}, call('ferret#position#cursor', [positions] + expected))
    endfor
    call assert_equal([['a', "\u0301b"], 0], ferret#text#parts("a\n\u0301b"))
  finally
    let &regexpengine = engine
  endtry
  let sample = "🙂e\u0301\u2028\u2029x\r\ny\r"
  let positions = ferret#position#index(sample, 0)
  for [line, unit, row, col, byte] in [[0, 0, 1, 1, 0], [0, 2, 1, 5, 4], [0, 3, 1, 6, 5],
        \ [0, 4, 1, 8, 7], [1, 0, 1, 11, 10], [2, 0, 1, 14, 13],
        \ [3, 0, 2, 1, 16], [4, 0, 2, 3, 18]]
    let pos = {'line': line, 'character': unit}
    call assert_equal([row, col], ferret#position#point(positions, line, unit))
    call assert_equal(pos, ferret#position#cursor(positions, row, col))
    call assert_equal(byte, ferret#position#offset(positions, pos))
  endfor
  for [text, eol, expected] in [["x\n", 1, [1, 2]], ["x\n", 0, [2, 1]]]
    let positions = ferret#position#index(text, eol)
    call assert_equal(expected, ferret#position#point(positions, 1, 0))
    call assert_equal(2, ferret#position#offset(positions, {'line': 1, 'character': 0}))
    call assert_equal({'line': 0, 'character': 1}, ferret#position#cursor(positions, 1, 2))
  endfor
  call assert_equal([1, 1], ferret#position#point(ferret#position#index('', 1), 0, 0))
  let positions = ferret#position#index('🙂', 0)
  for [Func, args] in [['ferret#position#cursor', [1, 2]], ['ferret#position#point', [0, 1]],
        \ ['ferret#position#point', [0, 3]], ['ferret#position#point', [1, 0]]]
    try
      call call(Func, [positions] + args)
      call assert_report('accepted invalid coordinates ' . string(args))
    catch /^Ferret:/
    endtry
  endfor

  call s:Edit("return 1\n")
  let before = FerretVimWait({-> ferret#language#diagnostics(buffer)}, 'one displayed row')
  call append(1, '')
  setlocal noendofline
  doautocmd TextChanged
  call cursor(2, 1)
  FerretInfo
  let after = FerretVimWait({-> ferret#language#diagnostics(buffer)}, 'second displayed row')
  call assert_true(after.version > before.version)
  call assert_equal("return 1\n", ferret#text#source(buffer))

  call s:Edit('return [' . repeat('1,', 799) . '1]')
  call FerretVimWait({-> len(prop_list(1)) == 801}, 'all semantic token properties')
  call assert_equal([1, 1607], [prop_list(1)[0].col, prop_list(1)[-1].col])

  let encoding = &encoding
  try
    set encoding=latin1
    call s:Edit('let v = "' . nr2char(233) . '"' . "\rreturn )")
    let result = FerretVimLanguage('diagnostics', {}, buffer)
    call assert_equal({'line': 0, 'column': 19}, result.diagnostics[0].range.start)
  finally
    let &encoding = encoding
  endtry
endfunction

function! s:LanguageInputOutline() abort
  let buffer = s:Open('choices.fql', 'return true')
  call s:Edit("func revised(x) => x\nreturn revised(1)")
  call cursor(2, 8)
  FerretSymbols
  let popup = FerretVimWait({-> get(popup_list(), 0, 0)}, 'outline choices')
  " Use the real outline context to exercise the inputlist path on +popupwin builds.
  let Callback = popup_getoptions(popup).callback
  let [context, points] = get(Callback, 'args')
  let InputChoice = function(substitute(get(Callback, 'name'), 'PopupChoice$', 'InputChoice', ''))
  let labels = getbufline(winbufnr(popup), 1, '$')
  call popup_close(popup, -1)
  call feedkeys("0\<CR>", 'nt')
  call InputChoice(context, points, labels)
  call assert_equal([2, 8], getcurpos()[1:2])
  call cursor(2, 9)
  call feedkeys("1\<CR>", 'nt')
  call InputChoice(context, points, labels)
  call assert_equal([2, 9], getcurpos()[1:2])
  call cursor(2, 8)
  call feedkeys("1\<CR>", 'nt')
  call InputChoice(context, points, labels)
  call assert_equal([1, 6], getcurpos()[1:2])
endfunction

function! s:LanguageWatchdog() abort
  let original = g:ferret.language_server_path
  try
    let g:ferret.language_server_path = $EDITORIUM_VIM_CATALOG_PROXY
    FerretLanguageRestart
    let sibling = s:Open('watch-sibling.fql', 'return 2')
    let source = s:Open('watch.fql', 'return 1')
    call FerretVimWait({-> ferret#language#diagnostics(source)}, 'initial analysis')
    let pid = ferret#lsp#status().pid
    call s:Edit('return ) // hold watchdog')
    FerretInfo
    call ferret#lsp#notify('editoriumTest/replyWhileBlocked', {'textDocument': {'uri': ferret#text#uri(expand('%:p'))}})
    call system(shellescape($EDITORIUM_VIM_CATALOG_PROXY) . ' block-vim')
    call assert_equal(0, v:shell_error)
    let popup = FerretVimWait({-> get(popup_list(), 0, 0)}, 'queued hover')
    call assert_equal(['queued hover'], getbufline(winbufnr(popup), 1, '$'))
    call popup_close(popup)
    let current = FerretVimWait({-> ferret#language#diagnostics(source)}, 'queued publication')
    call assert_equal(1, len(current.diagnostics))
    execute 'buffer ' . sibling
    call s:Edit('return 3')
    call assert_equal([], FerretVimLanguage('diagnostics', {}, sibling).diagnostics)
    call assert_equal(pid, ferret#lsp#status().pid)

    FerretInfo
    call assert_match('timed out on textDocument/hover', FerretVimWait({-> ferret#lsp#status().failure}, 'silent request timeout', 12))
    FerretLanguageRestart
    call FerretVimWait({-> ferret#language#diagnostics(sibling)}, 'restored analysis')
    call s:Edit('return ) // hold publication only')
    call assert_match('stopped acknowledging document changes', FerretVimWait({-> ferret#lsp#status().failure}, 'silent publication timeout', 12))
    FerretLanguageRestart
    call FerretVimWait({-> ferret#language#diagnostics(sibling)}, 'analysis after silent publication')
  finally
    let g:ferret.language_server_path = original
    call ferret#language#stop()
  endtry
endfunction

function! s:LanguageStaleness() abort
  let original = g:ferret.language_server_path
  try
    let g:ferret.language_server_path = $EDITORIUM_VIM_CATALOG_PROXY
    FerretLanguageRestart
    let source = s:Open('late.fql', 'return 1')
    let first = FerretVimWait({-> ferret#language#diagnostics(source)}, 'initial fixture diagnostics')
    call s:Edit('return ) // hold same source')
    call FerretVimWait({-> filereadable('publication-held')}, 'held current diagnostic')
    call delete('publication-held')
    call setline(1, 'return true')
    call setline(1, 'return ) // hold same source')
    call ferret#lsp#notify('editoriumTest/releaseDiagnostic', {'textDocument': {'uri': ferret#text#uri(expand('%:p'))}})
    let same = FerretVimWait({-> ferret#language#diagnostics(source)}, 'same-source diagnostic')
    call assert_equal(1, len(same.diagnostics))
    call delete('stale-publication-sent')
    call s:Edit('return ) // hold')
    call FerretVimWait({-> filereadable('publication-held')}, 'held diagnostic receipt')
    call s:Edit('return 2')
    call FerretVimWait({-> filereadable('stale-publication-sent')}, 'out-of-order publication')
    sleep 20m
    let latest = FerretVimWait({-> ferret#language#diagnostics(source)}, 'current fixture diagnostics')
    call assert_true(latest.version > first.version)
    call assert_equal([], latest.diagnostics)
    call assert_equal([], sign_getplaced(source, {'group': 'ferret-diagnostics'})[0].signs)
    for revision in range(1, 4)
      let expected = 'return ) // hold budget ' . revision
      call s:Edit(expected)
      call FerretVimWait({-> readfile('publication-held') ==# [expected]}, 'held source revision ' . revision)
    endfor
    call s:Edit('return ) // hold budget 5')
    FerretInfo
    call s:Edit('return ) // hold budget 6')
    FerretInfo
    call ferret#lsp#notify('editoriumTest/budgetBarrier', {})
    call FerretVimWait({-> filereadable('budget-barrier')}, 'source budget receipt')
    call assert_equal(['return ) // hold budget 4'], readfile('publication-held'))
    call s:Edit('return 3')
    call ferret#lsp#notify('editoriumTest/releaseDiagnostic', {'textDocument': {'uri': ferret#text#uri(expand('%:p'))}})
    let current = FerretVimWait({-> ferret#language#diagnostics(source)}, 'latest revision after backpressure')
    call assert_equal([], current.diagnostics)
    call assert_true(current.version > latest.version)
    call s:Edit('return ) // hold again')
    FerretInfo
    call FerretVimWait({-> filereadable('hover-held')}, 'held hover reply')
    bwipeout!
    edit late.fql
    let reopened = bufnr()
    call assert_notequal(source, reopened)
    call FerretVimWait({-> filereadable('stale-hover-sent')}, 'hover reply after close')
    let current = FerretVimWait({-> ferret#language#diagnostics(reopened)}, 'reopened fixture diagnostics')
    call assert_equal([], current.diagnostics)
    call assert_equal([], popup_list())
    call assert_equal(['return 1'], readfile('late.fql'))
  finally
    let g:ferret.language_server_path = original
    call ferret#language#stop()
  endtry
endfunction

function! s:LanguageDependencies() abort
  let executable = g:ferret.language_server_path
  try
    let g:ferret.language_server_path = getcwd() . '/absent ferretd'
    FerretLanguageRestart
    call s:Open('dependency-free.fql', 'return 3')
    call assert_equal('ferret', &l:filetype)
    call assert_equal('ferretKeyword', synIDattr(synID(1, 1, 1), 'name'))
    call assert_equal(0, ferret#lsp#status().pid)
    call assert_equal('', &l:omnifunc)
    call assert_match('absent ferretd', execute('FerretInfo'))
  finally
    let g:ferret.language_server_path = executable
    call ferret#language#stop()
  endtry
endfunction

function! s:LanguageExecution() abort
  let buffer = s:Open('simultaneous.fql', 'return 19')
  call FerretVimLanguage('diagnostics', {}, buffer)
  let pid = ferret#lsp#status().pid
  let run = ferret#runtime#start(0, {})
  call s:Edit('return )')
  call assert_equal(1, len(FerretVimLanguage('diagnostics', {}, buffer).diagnostics))
  call assert_equal('19', FerretVimTestTerminal(run).result)
  call assert_equal(['return 19'], readfile('simultaneous.fql'))
  call assert_equal(pid, ferret#lsp#status().pid)
  let loss = FerretVimLanguageTransition('server.disrupt', {'pid': pid})
  call assert_match('disconnected', loss.failure)
  call assert_equal([], sign_getplaced(buffer, {'group': 'ferret-diagnostics'})[0].signs)
  FerretLanguageRestart
  call assert_equal(1, len(FerretVimLanguage('diagnostics', {}, buffer).diagnostics))
  call assert_notequal(pid, ferret#lsp#status().pid)
  call ferret#language#stop()
  call assert_equal(0, ferret#lsp#status().pid)
  call assert_true(ferret#rpc#running())
endfunction

function! FerretVimLanguageCases() abort
  return map(['LanguageDiagnostics', 'LanguageInteractions', 'LanguageStaleness', 'LanguagePositions', 'LanguageInputOutline',
        \ 'LanguageWatchdog', 'LanguageDependencies', 'LanguageExecution'],
        \ {_, name -> [name, function('s:' . name)]})
endfunction
