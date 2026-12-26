# Limitações conhecidas

O que o app ainda não faz ou faz com ressalvas. O que está planejado fica em
[roadmap.md](roadmap.md).

- O servidor não é autenticado pelo app (o cliente oficial também não guarda
  a identidade dos servidores): quem está no caminho da rede no momento da
  conexão consegue se passar por ele. Ver [seguranca.md](seguranca.md).
- Sem definir o próprio avatar e sem mensagens para quem está desconectado.
- Administração do servidor: conferida só em TeamSpeak 6 (6.0.0-beta15.1). Num
  servidor TeamSpeak 3 os comandos devem ser os mesmos, mas isso não foi
  testado, e lá o que você não pode fazer não aparece esmaecido: você descobre
  pela recusa. No TeamSpeak 6 também há permissões que o servidor não informa
  (por exemplo, procurar pessoas e quase todos os "poderes" contra outra
  pessoa); elas ficam acesas.
- Vários servidores (abas): fala-se em um servidor por vez; mutar o microfone,
  mutar os alto-falantes e o status ausente valem para todos de uma vez (por
  servidor só há "silenciar esta aba"); no máximo 8 abas; as abas não são
  reabertas ao iniciar o app. O microfone não muda de servidor sozinho: se
  você sair do servidor em que falava e sobrarem dois ou mais, ninguém ouve
  você até escolher a aba. Das abas que não estão à vista só tocam os avisos
  que são com você (cutucada, ser movido, expulso ou banido, a conexão cair
  ou voltar). Conferido com dois servidores TeamSpeak 6 de teste e por
  medição; ouvir dois servidores ao mesmo tempo não foi julgado de ouvido.
- Ícone na barra de menus/bandeja: em tela cheia no macOS, fechar a janela só
  sai dela, sem escondê-la. Com a janela fechada, uma cutucada toca o aviso
  sonoro, mas a janela dela só é vista ao abrir o app. No Windows o ícone
  compila, mas nunca foi visto funcionando.
- Arquivos de canal são carregados inteiros na memória (limite de 256 MB).
- Scripts: rodam dentro da janela do app, então valem enquanto ele está
  aberto; com a janela minimizada ou fechada por muito tempo, o sistema pode atrasar os
  temporizadores (`ts.every`, `ts.at`) — isso ainda não foi medido. No macOS,
  erros que nascem numa chamada do `ts` (um pedido recusado, por exemplo) saem
  sem o número da linha; os do próprio código saem com ele. Os scripts não
  guardam dados entre uma execução e outra.

- Cancelamento de eco no macOS: no automático, só liga sozinho nos alto-falantes do Mac, em monitor e em TV. Com caixa USB ou Bluetooth, escolha "Sempre" no painel do microfone.
- Cancelamento de eco no Windows: é próprio do app, só tira o que o app toca (não o som de jogos e de outros programas) e foi medido só em salas simuladas, nunca num Windows de verdade. No primeiro segundo de conversa, e logo depois de mudar o volume da caixa, um pouco de eco ainda passa.
- macOS: enquanto outro programa está em chamada com o microfone embutido, o app também passa a usar a unidade de voz do sistema (a voz chegaria quase inaudível sem ela), menos com o cancelamento de eco em "Desligado". E, com o cancelamento ligado no Furito, outros programas que gravem o microfone embutido do jeito comum podem recebê-lo baixo. Ver [áudio](audio.md).
- Com caixas de som, começar a falar enquanto um aviso sonoro toca corta o início da frase (até o aviso acabar). Ao trocar de fone para caixas sem mudar o dispositivo no app, o primeiro aviso ainda pode vazar; do segundo em diante é segurado.
- Digitação no meio de uma frase: a supressão neural a reduz (4 dB a mais de relação sinal/distorção que a clássica, com teclado sintético), mas não a zera; nas pausas ela sai bem mais baixa, e 1 s depois da última voz o microfone fecha. A supressão neural e os limiares do detector foram medidos com vozes sintetizadas do macOS, leituras gravadas e ruídos gravados (ver [áudio](audio.md#medir)), não com a voz e o microfone de quem usa.
- O que se parece com voz passa pela supressão neural e abre o microfone: tosse, espirro, risada, cachorro, choro de bebê, e a fala de outras pessoas (TV, alguém conversando no cômodo, a voz dos outros saindo pela caixa de som). Para a rede do RNNoise isso é fala; só as vozes bem fracas são seguradas. Com gente falando por perto, use "Calibrar com a minha voz" no painel do microfone: o que chegar bem mais fraco que a sua voz deixa de abrir o microfone (uma voz de fundo 20 dB abaixo da sua quase não abre mais; a 10 dB, quase não muda). O que abre o microfone por engano o mantém aberto por pelo menos 1 s. O que estiver tão alto quanto você só "Apertar para falar" resolve.
- Ao distribuir o app, o aviso de licença do RNNoise (BSD) precisa ir junto: os scripts o põem dentro do `.app` (`Contents/Resources/licencas`) e, no Windows, na pasta `build/bin/licencas`, que deve acompanhar o `.exe`.
- O soundboard não traz sons prontos: gravações de meme têm dono e não podem vir junto com o app.
- O app de `make mac` depende do `libopus`/`libopusfile` do Homebrew e só roda no Mac em que foi gerado; para levar a outro Mac, `make mac-dist` põe as bibliotecas dentro dele.
- Fone Bluetooth usado também como microfone: ao abrir o microfone do fone, o macOS o passa para o modo de chamada e todo o som fica com qualidade de telefone. É do Bluetooth, não do app; para manter a qualidade, use outro microfone. No macOS o painel do microfone avisa e oferece o do Mac com um clique (com a tampa fechada ele não funciona); no Windows, escolha em Ajustes → Áudio.
- Música em estéreo toca em mono enquanto o cancelamento de eco está agindo (caixas de som, ou outro programa em chamada com o microfone do Mac). Com fone, toca em estéreo.
- Compartilhamento de tela: só entre clientes Furito (não é compatível com o do cliente TeamSpeak 6), sem áudio do sistema, e a conexão direta revela o IP entre os participantes (ver a seção própria).
- A versão mostrada pelos clientes oficiais continua a assinada ("3.?.? … Linux"); "Furito TS 1.4.0" só aparece entre clientes Furito.
