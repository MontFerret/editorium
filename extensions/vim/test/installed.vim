call writefile(['RETURN true'], 'installed.fql')
edit installed.fql
call assert_equal('ferret', &l:filetype)
call assert_equal('// %s', &l:commentstring)
call assert_equal('ferretKeyword', synIDattr(synID(1, 1, 1), 'name'))
call assert_equal(1, len(globpath(&runtimepath, 'ftdetect/ferret.vim', 0, 1)))
help ferret
call assert_equal('ferret.txt', expand('%:t'))
call writefile([json_encode({'version': v:versionlong, 'errors': v:errors})], $EDITORIUM_VIM_OUTPUT)
if !empty(v:errors)
  cquit
endif
qa!
