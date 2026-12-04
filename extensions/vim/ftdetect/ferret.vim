autocmd BufRead,BufNewFile *.fql if empty(&l:filetype) | setfiletype ferret | endif
