" The Go harness supplies an isolated home and explicit runtime paths.
set nocompatible noloadplugins nomodeline noexrc noswapfile nobackup nowritebackup noundofile
set encoding=utf-8
let &runtimepath = $VIMRUNTIME
let &packpath = escape(substitute($EDITORIUM_VIM_PACKPATH, '\\', '/', 'g'), ',')
if !empty($EDITORIUM_VIM_RUNTIME)
  let &runtimepath = escape(substitute($EDITORIUM_VIM_RUNTIME, '\\', '/', 'g'), ',') . ',' . &runtimepath
endif
if !empty(&packpath)
  let &packpath .= ',' . $VIMRUNTIME
  set loadplugins
endif
set nohidden
filetype plugin on
syntax enable
