scriptencoding utf-8

function! s:Edit(name) abort
  execute 'edit ' . fnameescape(getcwd() . '/' . a:name)
endfunction

function! s:Recognition() abort
  call writefile(['RETURN 1'], 'saved file.fql')
  call s:Edit('saved file.fql')
  call assert_equal('ferret', &l:filetype)
  call s:Edit('new.fql')
  call assert_equal('ferret', &l:filetype)
  let first = bufnr()
  silent write
  bwipeout
  call s:Edit('new.fql')
  call assert_notequal(first, bufnr())
  call assert_equal('ferret', &l:filetype)
  call s:Edit('unrelated.txt')
  call assert_notequal('ferret', &l:filetype)
  call assert_false(exists('b:current_syntax') && b:current_syntax ==# 'ferret')
  call assert_notequal('// %s', &l:commentstring)
endfunction

function! s:FiletypeOverride() abort
  filetype off
  augroup ferret_test_override
    autocmd!
    autocmd BufRead,BufNewFile override.fql setfiletype text
  augroup END
  filetype on
  call s:Edit('override.fql')
  call assert_equal('text', &l:filetype)
  call assert_notequal('// %s', &l:commentstring)
  autocmd! ferret_test_override
endfunction

function! s:BufferOptions() abort
  set shiftwidth=7 expandtab autoindent
  let saved = [&g:comments, &g:commentstring, &g:formatoptions, &g:shiftwidth, &g:expandtab, &g:autoindent]
  call s:Edit('options.fql')
  call assert_equal('s1:/*,mb:*,ex:*/,://', &l:comments)
  call assert_equal('// %s', &l:commentstring)
  call assert_equal(saved[2:], [&l:formatoptions, &l:shiftwidth, &l:expandtab, &l:autoindent])
  let first = bufnr()
  setlocal shiftwidth=3 commentstring=#\ %s
  call s:Edit('sibling.fql')
  call assert_equal('// %s', &l:commentstring)
  call assert_equal(7, &l:shiftwidth)
  execute 'buffer ' . first
  call assert_equal('# %s', &l:commentstring)
  call assert_equal(3, &l:shiftwidth)
  runtime ftplugin/ferret.vim
  call assert_equal('# %s', &l:commentstring)
  setlocal filetype=editorium_test_control
  call assert_equal(saved[0:1], [&l:comments, &l:commentstring])
  call assert_equal(3, &l:shiftwidth)
  call assert_notequal('ferret', get(b:, 'current_syntax', ''))
  setlocal filetype=ferret
  call assert_equal('// %s', &l:commentstring)
  call assert_equal(saved, [&g:comments, &g:commentstring, &g:formatoptions, &g:shiftwidth, &g:expandtab, &g:autoindent])
endfunction

function! s:Group(line, token, group) abort
  let text = getline(a:line)
  let column = type(a:token) == v:t_number ? a:token : stridx(text, a:token) + 1
  call assert_true(column > 0, string(a:token) . ' in ' . text)
  call assert_equal(a:group, synIDattr(synID(a:line, column, 1), 'name'), text)
endfunction

function! s:Syntax() abort
  call s:Edit('syntax.fql')
  call setline(1, ['fUnC add(a) => a + 1.5e-3',
        \ 'LET x = [STD::MATH::ABS(@input), FALSE, null, 100ms]',
        \ 'RETURN "a\" RETURN" // FUNC',
        \ "'it''s' ´raw \\´ RETURN´",
        \ '/* first', '   FUNC 42 */ RETURN x',
        \ '`literal RETURN', ' ${ {x: "}"}.x + `nested ${1}` } rest', 'end`',
        \ 'return [1..3, 2.5H, 2e+4] ?? []',
        \ 'return FOO("false") && !~1 || false',
        \ 'FUNC COUNT(x) => x',
        \ 'RETURN FOR::MATH::COUNT([1, 2])',
        \ 'RETURN (true)',
        \ 'RETURN FOO() ON ERROR RETRY 3 DELAY 1s',
        \ 'RETURN FOO() ON TIMEOUT FAIL',
        \ 'RETURN [error, delay, retry, fail, _]'])
  call s:Group(1, 1, 'ferretKeyword')
  call s:Group(1, 6, 'ferretFunction')
  call s:Group(1, 13, 'ferretOperator')
  call s:Group(1, 20, 'ferretNumber')
  call s:Group(2, 9, 'ferretDelimiter')
  call s:Group(2, 10, 'ferretNamespace')
  call s:Group(2, 15, 'ferretNamespace')
  call s:Group(2, 21, 'ferretFunction')
  call s:Group(2, 25, 'ferretParameter')
  call s:Group(2, 34, 'ferretBoolean')
  call s:Group(2, 'null', 'ferretConstant')
  call s:Group(2, '100ms', 'ferretNumber')
  call s:Group(3, 10, 'ferretEscape')
  call s:Group(3, 14, 'ferretString')
  call s:Group(3, 25, 'ferretComment')
  call s:Group(4, 4, 'ferretSingleQuoteEscape')
  call s:Group(4, '\´', 'ferretAcuteEscape')
  call s:Group(6, 4, 'ferretComment')
  call s:Group(6, 15, 'ferretKeyword')
  call s:Group(7, 11, 'ferretTemplate')
  call s:Group(8, 2, 'ferretDelimiter')
  call s:Group(8, 11, 'ferretString')
  call s:Group(8, '1}', 'ferretNumber')
  call s:Group(8, 36, 'ferretTemplate')
  call s:Group(10, 10, 'ferretOperator')
  call s:Group(10, 16, 'ferretNumber')
  call s:Group(10, 21, 'ferretNumber')
  call s:Group(11, 8, 'ferretFunction')
  call s:Group(11, '&&', 'ferretOperator')
  call s:Group(11, '||', 'ferretOperator')
  call s:Group(12, 'COUNT', 'ferretFunction')
  call s:Group(13, 'FOR', 'ferretNamespace')
  call s:Group(13, 'COUNT', 'ferretFunction')
  call s:Group(14, 'RETURN', 'ferretKeyword')
  call s:Group(15, 'ON', 'ferretKeyword')
  call s:Group(15, 'ERROR', 'ferretRecoveryCondition')
  call s:Group(15, 'RETRY', 'ferretRecoveryAction')
  call s:Group(15, '3', 'ferretRetryCount')
  call s:Group(15, 'DELAY', 'ferretRetryDelay')
  call s:Group(16, 'TIMEOUT', 'ferretRecoveryCondition')
  call s:Group(16, 'FAIL', 'ferretRecoveryAction')
  call s:Group(17, 'error', '')
  call s:Group(17, 'delay', '')
  call s:Group(17, '_', 'ferretParameter')
  call setline(1, ['LET msg = ""', 'RETURN msg', "LET msg = ''", 'RETURN msg',
        \ 'RETURN "a""b"', "RETURN 'a''b'",
        \ 'RETURN count(@source)', 'COLLECT WITH COUNT INTO n',
        \ 'QUERY COUNT (payload) IN source',
        \ 'RETURN FOO() ON ERROR RETRY 3 OR FAIL',
        \ 'RETURN FOO() ON ERROR RETRY 3 DELAY 1s OR FAIL',
        \ 'RETURN FOO() ON ERROR RETRY 3 DELAY @pause BACKOFF EXPONENTIAL',
        \ '  OR FAIL', 'RETURN enabled OR fail',
        \ 'RETURN [FOO() ON ERROR RETRY 3 DELAY (a || b), enabled OR fail]',
        \ 'RETURN FOO() ON ERROR RETRY 3 DELAY DURATION(@ms, "ms") OR FAIL'])
  call s:Group(1, '""', 'ferretString')
  call s:Group(2, 'RETURN', 'ferretKeyword')
  call s:Group(3, "''", 'ferretString')
  call s:Group(4, 'RETURN', 'ferretKeyword')
  call s:Group(5, '""', 'ferretDoubleQuoteEscape')
  call s:Group(6, "''", 'ferretSingleQuoteEscape')
  call s:Group(7, 'count', 'ferretFunction')
  call s:Group(8, 'COUNT', 'ferretKeyword')
  call s:Group(9, 'COUNT', 'ferretQueryModifier')
  call s:Group(10, 'FAIL', 'ferretRecoveryAction')
  call s:Group(11, 'FAIL', 'ferretRecoveryAction')
  call s:Group(12, '@pause', 'ferretParameter')
  call s:Group(13, 'FAIL', 'ferretRecoveryAction')
  call s:Group(14, 'fail', '')
  call s:Group(15, 'fail', '')
  call s:Group(16, 'FAIL', 'ferretRecoveryAction')
  call assert_equal(synIDtrans(hlID('Function')), synIDtrans(hlID('ferretFunction')))
endfunction

function! s:Latin1Syntax() abort
  set encoding=latin1
  try
    call s:Edit('latin1.fql')
    let quote = nr2char(180)
    call setline(1, 'RETURN ' . quote . 'FUNC' . quote)
    call s:Group(1, 'FUNC', 'ferretString')
  finally
    set encoding=utf-8
  endtry
endfunction

let s:results = []
let s:cases = map(['Recognition', 'FiletypeOverride', 'BufferOptions', 'Syntax', 'Latin1Syntax'],
      \ {_, name -> [name, function('s:' . name)]})
if !empty($EDITORIUM_VIM_DAEMON)
  let g:ferret = {'bridge_path': $EDITORIUM_VIM_BUILT, 'daemon_path': $EDITORIUM_VIM_DAEMON,
        \ 'language_server_path': $EDITORIUM_VIM_DAEMON}
  execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/runtime_native.vim')
  execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/language_native.vim')
  let s:runtime = FerretVimRuntimeCases()
  let s:shutdown = remove(s:runtime, -1)
  call extend(s:cases, s:runtime)
  call extend(s:cases, FerretVimLanguageCases())
  execute 'source ' . fnameescape(expand('<sfile>:p:h') . '/debug_native.vim')
  call extend(s:cases, FerretVimDebugCases())
  call add(s:cases, s:shutdown)
endif
for [s:name, s:Case] in s:cases
  let v:errors = []
  try
    %bwipeout!
    call call(s:Case, [])
  catch
    call add(v:errors, v:exception . ' at ' . v:throwpoint)
  endtry
  call add(s:results, {'name': s:name, 'errors': v:errors})
endfor
call writefile([json_encode({'version': v:versionlong, 'tests': s:results})], $EDITORIUM_VIM_OUTPUT)
if !empty(filter(copy(s:results), '!empty(v:val.errors)'))
  cquit
endif
qa!
