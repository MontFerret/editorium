if exists('b:current_syntax')
  finish
endif
scriptencoding utf-8

let s:cpo = &cpoptions
set cpoptions&vim
syntax case ignore
syntax iskeyword 48-57,65-90,95,97-122

" Lexical rules follow the Ferret v2 grammar pinned by ferretd.json.
syntax match ferretFunction /\<[a-z][a-z0-9_]*\ze\_s*(/
syntax match ferretKeyword /\<\%(AS\|AT\|COLLECT\|DELETE\|DISPATCH\|DISTINCT\|DO\|EVENT\)\>/
syntax match ferretKeyword /\<\%(FILTER\|FOR\|LET\|LIMIT\|MATCH\|OPTIONS\|RETURN\)\>/
syntax match ferretKeyword /\<\%(SORT\|USE\|USING\|VAR\|WAITFOR\|WHEN\|WHILE\|WITH\)\>/
syntax match ferretKeyword /\<\%(AGGREGATE\|ALL\|ANY\|ASC\|BACKOFF\|COUNT\|DESC\|EVERY\)\>/
syntax match ferretKeyword /\<\%(EXISTS\|INTO\|JITTER\|KEEP\|LEAST\|ONE\|TIMEOUT\|TRIGGER\|VALUE\)\>/
syntax match ferretKeyword /\<FUNC\>/ nextgroup=ferretFunction skipwhite skipnl skipempty
syntax match ferretFunction /\<COUNT\ze\_s*(/
syntax match ferretKeyword /\<QUERY\>/ nextgroup=ferretQueryModifier skipwhite skipnl skipempty
syntax match ferretQueryModifier /\<\%(COUNT\|EXISTS\|ONE\)\>/ contained
syntax match ferretOperator /\<\%(AND\|IN\|LIKE\|NOT\|OR\)\>/
syntax match ferretBoolean /\<\%(TRUE\|FALSE\)\>/
syntax match ferretConstant /\<\%(NONE\|NULL\)\>/
syntax match ferretParameter /\<_\>/

syntax match ferretOperator /&&\|||/
syntax match ferretOperator #\.\.\.?\|<[-=]\|>=\|==\|!=\|!\~\|=\~\|=>\|??\|\~?\|[+*/-]=\|++\|--\|[<>!+*/%=.?\~-]#
syntax match ferretDelimiter /[][(){},;:]/
syntax match ferretParameter /@[a-z][a-z0-9_]*/
syntax match ferretNumber /\<\d\+\>/
syntax match ferretNumber /\<\%(0\|[1-9]\d*\)\%(\.\d\+\%([eE][+-]\?\d\+\)\?\|[eE][+-]\?\d\+\)\>/
syntax match ferretNumber /\<\%(0\|[1-9]\d*\)\%(\.\d\+\)\?\%([eE][+-]\?\d\+\)\?\%(MS\|[SMHD]\)\>/
syntax match ferretNamespace /\<[a-z][a-z0-9_]*\ze::/ nextgroup=ferretNamespaceSeparator
syntax match ferretNamespaceSeparator /::/ contained nextgroup=ferretNamespace,ferretFunction skipwhite skipnl skipempty

" Recovery words such as ERROR and RETRY are ordinary identifiers elsewhere.
syntax match ferretKeyword /\<ON\ze\_s\+\%(ERROR\|TIMEOUT\)\>/ nextgroup=ferretRecoveryCondition skipwhite skipnl skipempty
syntax match ferretRecoveryCondition /\<\%(ERROR\|TIMEOUT\)\>/ contained nextgroup=ferretRecoveryAction skipwhite skipnl skipempty
syntax match ferretRecoveryAction /\<\%(FAIL\|RETURN\)\>/ contained
syntax match ferretRecoveryAction /\<RETRY\>/ contained nextgroup=ferretRetryCount,ferretRetryDelay,ferretRetryOr skipwhite skipnl skipempty
syntax match ferretRetryCount /\<\d\+\>/ contained nextgroup=ferretRetryDelay,ferretRetryOr skipwhite skipnl skipempty
syntax match ferretRetryDelay /\<DELAY\>/ contained nextgroup=ferretRetryOperand skipwhite skipnl skipempty
" Strings and balanced groups keep spaces and delimiters inside the operand.
syntax region ferretRetryOperand transparent start=/[^])};,[:space:]]/ end=/\s\|[])};,]\|$/me=s-1 contained
      \ contains=@ferretExpression,ferretRetryGroup nextgroup=ferretRetryBackoff,ferretRetryOr skipwhite skipnl skipempty
syntax region ferretRetryGroup transparent matchgroup=ferretDelimiter start=/(/ end=/)/ contained contains=@ferretExpression,ferretRetryGroup
syntax region ferretRetryGroup transparent matchgroup=ferretDelimiter start=/\[/ end=/\]/ contained contains=@ferretExpression,ferretRetryGroup
syntax region ferretRetryGroup transparent matchgroup=ferretDelimiter start=/{/ end=/}/ contained contains=@ferretExpression,ferretRetryGroup
syntax match ferretRetryBackoff /\<BACKOFF\>/ contained nextgroup=ferretRetryOperand skipwhite skipnl skipempty
syntax match ferretRetryOr /\%(\<OR\>\|||\)\ze\_s*\%(FAIL\|RETURN\)\>/ contained nextgroup=ferretRecoveryAction skipwhite skipnl skipempty

syntax match ferretEscape contained /\\./
syntax match ferretDoubleQuoteEscape contained /""/
syntax match ferretSingleQuoteEscape contained /''/
syntax match ferretAcuteEscape contained /\\´/
syntax region ferretString matchgroup=ferretString start=+"+ skip=+\\.\|""+ end=+"+ contains=ferretEscape,ferretDoubleQuoteEscape
syntax region ferretString matchgroup=ferretString start=+'+ skip=+\\.\|''+ end=+'+ contains=ferretEscape,ferretSingleQuoteEscape
syntax region ferretString start=+´+ skip=+\\´+ end=+´+ contains=ferretAcuteEscape
syntax match ferretComment +//.*+
syntax region ferretComment start=+/\*+ end=+\*/+

syntax cluster ferretExpression contains=ferretKeyword,ferretOperator,ferretBoolean,ferretConstant,ferretDelimiter,ferretParameter,ferretNumber,ferretFunction,ferretNamespace,ferretString,ferretComment,ferretTemplate
syntax region ferretTemplate start=+`+ skip=+\\.+ end=+`+ contains=ferretEscape,ferretInterpolation
syntax region ferretInterpolation matchgroup=ferretDelimiter start=+${+ end=+}+ contained contains=@ferretExpression,ferretInterpolationBrace
syntax region ferretInterpolationBrace matchgroup=ferretDelimiter start=+{+ end=+}+ contained contains=@ferretExpression,ferretInterpolationBrace
syntax sync fromstart

highlight default link ferretKeyword Keyword
highlight default link ferretQueryModifier Keyword
highlight default link ferretOperator Operator
highlight default link ferretBoolean Boolean
highlight default link ferretConstant Constant
highlight default link ferretDelimiter Delimiter
highlight default link ferretParameter Identifier
highlight default link ferretNumber Number
highlight default link ferretFunction Function
highlight default link ferretNamespace Identifier
highlight default link ferretNamespaceSeparator Operator
highlight default link ferretRecoveryCondition Keyword
highlight default link ferretRecoveryAction Keyword
highlight default link ferretRetryCount Number
highlight default link ferretRetryDelay Keyword
highlight default link ferretRetryBackoff Keyword
highlight default link ferretRetryOr Operator
highlight default link ferretEscape SpecialChar
highlight default link ferretDoubleQuoteEscape SpecialChar
highlight default link ferretSingleQuoteEscape SpecialChar
highlight default link ferretAcuteEscape SpecialChar
highlight default link ferretString String
highlight default link ferretComment Comment
highlight default link ferretTemplate String

let b:current_syntax = 'ferret'
let &cpoptions = s:cpo
unlet s:cpo
