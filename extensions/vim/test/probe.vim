call writefile([json_encode({
      \ 'version': v:versionlong,
      \ 'classic': !has('nvim'),
      \ 'channel': has('channel'),
      \ 'syntax': has('syntax'),
      \ })], $EDITORIUM_VIM_OUTPUT)
qa!
