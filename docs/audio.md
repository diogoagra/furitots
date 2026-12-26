# Áudio

Como a voz é tratada do microfone até a rede, o que cada parte faz e o que foi
medido. Para o resumo, veja o [README](../README.md#recursos).

## Do microfone à rede

Do microfone até a rede: passa-altas → supressão de ruído → detecção de voz →
ganho automático → voz modificada → limitador → Opus (64 kbit/s, banda cheia,
com correção de erros).

A referência é o que um navegador faz numa videochamada (Google Meet): o
microfone não é cortado no meio da fala e a voz sai sempre no mesmo volume. As
mesmas gravações foram passadas pelo tratamento de microfone do Chrome 159 e
por este motor; ver [Comparação com o Chrome](#comparação-com-o-chrome).

- **Supressão de ruído**, de dois tipos, escolhidos no painel do microfone:
  - **Neural** (o padrão): o [RNNoise](https://gitlab.xiph.org/xiph/rnnoise)
    0.2 da Xiph.Org, uma rede treinada com fala e ruídos de verdade que
    decide, a cada 10 ms, quanto de cada faixa do som é voz. Tira também o que
    muda depressa (digitação, cliques) e no meio da fala. O código dele vem em
    `audio/rnnoise/` e é compilado junto com o app: não há nada a instalar.
    Cerca de 0,5% de um núcleo (Apple M4).
  - **Clássica**: espectral, própria (`audio/voiceproc.go`): o ruído de cada
    banda é estimado pelos mínimos do sinal e removido com filtro de Wiener.
    Só tira ruído constante (ventilador, chiado), até 24 dB.

  As duas rodam sempre, até com a supressão desligada, porque o detector de voz
  usa as medidas das duas; a escolha só decide qual áudio sai. Custa 20 ms de
  atraso em qualquer modo.

  Medido sem o detector de voz, com vozes sintetizadas do macOS e teclado
  sintético (`go test ./audio/ -run EvalNoiseSuppression`): nas pausas o
  ventilador cai 50 dB com a neural (24 dB com a clássica) e a digitação, 20 a
  23 dB (4 a 5 dB); o nível da fala fica igual nos dois. O RNNoise só reconhece
  uma fala quando a vogal chega e, até lá, apaga a consoante de sopro que abre
  a frase ("Chega" vira "ega"); por isso, do começo de cada trecho de fala até
  a rede reconhecer a voz, os quadros que são um chiado agudo que dura saem
  com o áudio da supressão clássica (`Engine.pick`). Só eles: o ambiente, as
  teclas e os cliques que entram junto com o começo da frase saem pelo
  RNNoise, como todo o resto.
- **Detecção de voz**: decide quando o microfone **abre**, não o que passa no
  meio da fala. Um quadro só conta como voz se a rede do RNNoise tem certeza
  disso (a probabilidade que ela devolve e quanto do som deixou passar) e se ele
  tem tom firme e se sustenta — uma batida de tecla engana a rede por instantes,
  mas desaba em milissegundos. Sem tom firme (voz rouca), a certeza da rede só
  vale depois de 100 ms com o nível firme. Um chiado que dura (palmas, passos)
  só conta como consoante de sopro se a rede ouvir fala nele. A decisão é tomada
  60 ms depois, já sabendo o que veio em seguida (`audio/engine.go`, `txFrame`);
  custa esses 60 ms de atraso. Vale igual para os dois tipos de supressão.

  Depois de aberto, o microfone **fica aberto até 1 s sem voz** (`holdFrames`):
  as pausas entre palavras e entre frases seguem na transmissão, e uma sílaba
  fraca que o detector não reconheceu chega inteira. Nas pausas de mais de
  200 ms sai o áudio do RNNoise 16 dB mais baixo, em qualquer modo de supressão,
  para a digitação não ir junto. (Até a versão 1.2.0 fora da voz saía silêncio,
  e era isso que os outros ouviam como corte.)

  A rede não olha o volume: a TV do outro cômodo ou alguém conversando longe
  do microfone é fala para ela. Por isso, depois de 600 ms sem voz, ela só
  abre o microfone com um som que tenha corpo (nível de −44 dBFS ou 4 dB acima
  do ruído); com a fala em andamento não há esse teste, porque sílabas fracas
  e finais de frase ficam abaixo disso.

  O que isso dá, medido (antes = versão 1.2.0):
  - frases com algum buraco (`EvalSpeechEdges`, supressão neural, 4 vozes
    sintetizadas e 6 leituras gravadas): voz normal em sala quieta, 19 de 49
    antes e 3 agora; voz baixa com ventilador, 46 de 76 antes e 4 agora. Fim de
    frase cortado: 3 e 14 antes, 0 e 1 agora;
  - só teclado sintético, sem ninguém falando (`EvalKeyboard`), 48 execuções
    de 10 s por teclado: o microfone não abre em nenhuma, nos dois tipos de
    supressão (com a clássica abria em 6 e 16);
  - ruídos gravados de verdade (`EvalNoiseLeak`: 16 tipos do ESC-50 e 2 leituras
    do LibriVox), supressão neural. É o preço de não cortar a fala: só com o
    ruído, o microfone fica aberto 273 s de 1280 s (eram 175), porque cada
    abertura por engano dura mais; com fala e o ruído 12 dB abaixo dela, o que
    sai fora da fala fica em média 14 dB abaixo da voz (eram 19). Teclado
    (39 dB), mouse (43 dB), respiração (35 dB) e chuva (58 dB) continuam longe;
    a média é puxada pelo que se parece com voz: choro de bebê (5 dB), porta
    rangendo (9 dB), tosse (11 dB) e cachorro (13 dB).

  O que a rede toma por voz passa, e ela toma por voz o que se parece com
  voz: tosse, espirro, risada, cachorro, choro de bebê, e a fala de outras
  pessoas (`EvalFarVoice`, com ninguém falando ao microfone: uma voz de fundo
  26 dB abaixo de uma voz normal o mantém aberto 88% do tempo — eram 66% —, e o
  ganho automático a aproxima do volume de uma voz normal; depois que você fala
  ele conhece a sua voz e quase não sobe com a dos outros). Contra a fala dos
  outros o que funciona é a sensibilidade, logo abaixo.

  **Sensibilidade** ("Mínimo para abrir", no painel do microfone): o que
  separa a sua voz da de quem está longe do microfone é o volume, e só você
  sabe o do seu. Com um mínimo definido, do silêncio só abre o microfone a voz
  que chega a esse nível; depois de aberto, a fala segue normalmente (sílabas
  fracas e finais de frase passam), e até 1 s depois da voz o mínimo cai à
  metade, para uma palavra dita mais baixo no meio da frase não ficar de fora.
  O botão **Calibrar com a minha voz** ouve você falar por 5 segundos (nada é
  transmitido enquanto isso) e põe o mínimo 12 dB abaixo do nível da sua voz;
  o controle ao lado ajusta à mão, e na ponta esquerda desliga (o padrão).
  Medido com cada voz calibrada assim (`EvalSensitivity`, 4 vozes
  sintetizadas): falando no nível da calibração ou 6 dB mais baixo, o mínimo não
  corta o começo de nenhuma das 32 frases; 11 dB mais baixo, corta 1. Uma voz de
  fundo 20 dB abaixo da sua deixa de manter o microfone aberto 89% do tempo e
  passa a 8%; 26 dB abaixo, 0%; 14 dB abaixo, de 89% para 70%. Vale só na
  detecção de voz: "por volume" e "apertar para falar" têm as próprias regras.

  **Por volume**: o limiar vale para o volume que os outros ouvem, já com o ganho
  automático (se ele estiver ligado), e o medidor mostra esse volume. Assim o
  mesmo limiar serve para qualquer microfone; antes, uma voz que chegava baixa
  nunca passava dele e nada era transmitido. Depois de aberto, metade do limiar
  basta para continuar, e o microfone fecha após 1 s abaixo disso.

  As vozes dessas medidas são sintetizadas ou de leitores gravados: o que elas
  não dizem é como fica a **sua** voz, no seu microfone. Para comparar de
  ouvido, o "Testar: ouvir minha voz" do painel do microfone, trocando o tipo.
  Sussurro: na detecção de voz, só abre se a rede o reconhecer (não foi medido).
- **Começo e fim das frases**: a voz só é confirmada depois de a palavra ter
  começado (a consoante inicial não tem tom), então os últimos 400 ms não
  transmitidos ficam guardados e a transmissão começa onde o som começou,
  passando por cima da parada de um "p" ou "t" se houver uma sílaba antes dela
  ("**se** precisar"). O trecho a mais entra numa fila e o atraso é recuperado
  em seguida, tirando períodos inteiros da voz (até 25% mais rápido, sem mudar
  o tom) e nas pausas. Numa pausa com o microfone aberto o RNNoise apaga a
  consoante de sopro que abre a palavra seguinte; ela é devolvida quando a voz é
  confirmada. Para medir com gravações de
  fala (cada avaliação mostra os dois tipos de supressão):
  `FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run 'EvalSpeechEdges|EvalNoiseSuppression|EvalRealSpeech' -v`
  e, para o teclado, `FURITO_EVAL=1 go test ./audio/ -run EvalKeyboard -v`.
- **Ganho automático** (`audio/micgain.go`): leva a voz a um volume só, de −6 a
  +26 dB. É aplicado na saída, 60 ms depois de medido, e a medida anda depressa
  no primeiro meio segundo de voz: a primeira frase já sai no volume certo. Só
  mede voz confirmada, quase ignora o que fica 10 dB abaixo da sua voz e não
  sobe a ponto de o ruído que sobrou passar de −42 dBFS. Recomeça ao trocar de
  microfone.
- **Cancelamento de eco** (`audio/echo.go`, só no macOS): com caixas de som, a
  voz dos outros sai pelo alto-falante, entra no microfone e volta para eles. A
  unidade de processamento de voz do macOS (`audio/vpio_darwin.c`) tira do
  microfone tudo o que o Mac toca, inclusive jogo e música de outros programas.
  No **Automático** (o padrão) ela liga quando a saída é um alto-falante do Mac,
  um monitor ou uma TV, e desliga quando um fone é plugado. USB e Bluetooth tanto
  podem ser fone como caixa: ficam sem ela até o microfone ouvir um aviso sonoro
  do app (ou escolha "Sempre"). Vale nos dispositivos escolhidos no app.

  Medido com o motor do app e a unidade de verdade, numa placa de som virtual, com
  o eco de uma sala simulada chegando ao microfone 6 e 18 dB abaixo da voz de quem
  fala: calado enquanto os outros falam, o eco que saía para eles a −28 e −40 dBFS
  (1.2.0) sai a −46 e −52; a voz de quem fala passa inteira (menos de 1 dB de
  diferença), também falando junto com os outros. Não foi medido com o microfone e
  os alto-falantes de verdade.

  O que ela custa: as vozes dos outros ficam uns 4 dB mais fracas entre 4 e 8 kHz,
  e o som dos outros programas cai por cerca de 1 s quando o microfone abre. O
  macOS os deixaria mais baixos o tempo todo; o app desfaz isso com
  `AudioDeviceDuck`, uma função do sistema fora dos cabeçalhos públicos (o Chrome
  e o Safari também a usam).

  Com ela ligada o sistema oferece o "Modo do Microfone" na Central de Controle,
  incluindo o Isolamento de Voz da Apple (que remove digitação até durante a
  fala); o painel do microfone tem um botão que abre esse seletor.

  **Sem cancelamento** (Windows, "Desligado", caixa que o app não reconheceu), o
  motor se protege como pode: enquanto os outros falam, o ganho automático não
  aprende com a voz deles e o microfone só abre com o que chega a até 12 dB abaixo
  da voz de quem o usa (`Engine.echoRisk`). Com fone, percebido pelos avisos
  sonoros, a proteção não se aplica. Medido (`EvalEcho`, 10 vozes): eco 18 dB
  abaixo da voz abre o microfone 17% do tempo em vez de 91%; 26 dB abaixo, 1% em
  vez de 88%; a 6 dB, quase não ajuda (90%). A própria fala perde até 2 pontos
  percentuais falando junto com os outros.
- **Gravação da conversa** (botão ● na barra): as vozes recebidas e o que
  você transmite, somados num WAV mono de 48 kHz (~345 MB por hora) em
  `~/Music/Furito TS/`. Avisos sonoros não entram. Enquanto grava, os
  outros veem o indicador de gravação ao lado do seu nome, como no cliente
  oficial; a gravação termina sozinha ao desconectar ou fechar o app. Clique
  direito no botão abre a pasta.
- **Recepção**: buffer de jitter adaptativo por pessoa, reconstrução de pacote
  perdido (FEC/PLC), nivelamento opcional do volume de cada voz e limitador
  na soma. O nivelamento sobe até 8× (+18 dB) quem chega baixo e só mede o
  que fica 8 dB acima do ruído de fundo da própria pessoa: um microfone
  aberto com ruído e ninguém falando não é amplificado. O volume por pessoa
  (até 400%) vem depois dele.
- **Vozes** (`audio/effects.go`):
  - **Tom e "cor" separados.** Mudar o tom reamostrando leva junto os
    formantes (a cor da voz, que vem do tamanho da garganta e da boca), e o
    resultado soa como uma fita acelerada ou lenta. A voz aguda, a grave, o
    monstro e o demônio mudam os dois por razões diferentes — entre um homem e
    uma mulher o tom quase dobra, mas os formantes mudam só uns 15% —, e é
    isso que faz soar como outra pessoa. O tom muda por WSOLA + reamostragem;
    a cor, por um bloco que mede o envelope do espectro e redistribui a
    intensidade dos harmônicos (`formantShifter`). Aguda = tom ×1,45 e
    formantes ×1,12; grave = ×0,76 e ×0,90; monstro = ×0,62 e ×0,72. O esquilo
    é a fita acelerada, de propósito.
  - **Demônio**: duas vozes da mesma boca (uma grave e outra uma oitava abaixo
    da original, com formantes de um bicho enorme), mais tremor, saturação e
    uma sala escura.
  - **Sussurro e robô** refazem a voz só a partir do envelope do espectro: o
    sussurro sai sem tom nenhum e o timbre do robô não oscila com a entonação.
  - **Consoantes**: a explosão de um "t", "p" ou "k" não tem forma de onda que
    continue em outro lugar; o esticador de tempo posiciona os trechos de modo
    que cada uma passe inteira e uma vez só (sem isso, com o tom do demônio,
    uma em cada quatro some).
  - **Volume**: todo efeito sai com o volume da voz que entrou. Quanto um
    efeito muda o volume depende da voz (um filtro de rádio tira mais de uma
    voz grave), então o app mede isso enquanto você fala e corrige aos poucos.
  - Atraso: ~33 ms nos efeitos só de tom (esquilo, alienígena), ~54 ms nos
    que mudam tom e cor e 21 ms no robô e no sussurro; os demais não atrasam.

  Os números de cada voz (razões de tom e de formantes, pesos das camadas)
  estão em `effectDefs` e são questão de gosto: foram conferidos por medida
  (ver [Medir](#medir)), não de ouvido.
- **Soundboard**: só arquivos seus (MP3, WAV, M4A, AIFF, FLAC, CAF pelo
  `afconvert` do macOS; OGG/Opus se houver `ffmpeg`), adicionados pelo botão
  ou arrastando para a janela. São copiados para
  `~/Library/Application Support/FuritoTS/sounds/` e transmitidos em
  modo música do Opus. Cada som pode ter um **atalho global** (botão de
  teclado no canto do som): toca mesmo com o app em segundo plano; em Ajustes
  → Atalhos há também o atalho "Parar o soundboard". Valem as mesmas regras
  dos outros atalhos (tecla de função ou do teclado numérico sozinha, ou
  combinação com Ctrl/Alt/Cmd).
- **Avisos sonoros** ("conectado", "usuário entrou no seu canal", "microfone
  mutado"…): o app traz o próprio pacote, feito de tons sintetizados por
  código (`backend/builtinsounds.go`) — notas curtas com timbre de sino macio,
  que sobem para o que chega ou liga e descem para o que sai ou desliga. Não
  há gravação nenhuma no projeto. O pacote é gravado na pasta de dados
  (`soundpacks/`) ao abrir, no formato dos pacotes de sons do TeamSpeak 3 (uma
  pasta com `settings.ini` e os `.wav`); quem preferir outros sons importa um
  pacote nesse formato pelo painel do microfone ("Importar pacote de sons…").
  Com os **alto-falantes mutados** os avisos também ficam calados (o que
  estiver tocando é cortado); só o próprio aviso de "som mutado" toca. O
  retorno local do soundboard some junto — o som continua indo para os outros.
  Os avisos nunca entram na
  transmissão; com caixas de som o microfone os capta, então enquanto um
  aviso toca nenhuma transmissão nova começa (quem já estava falando
  continua). O app aprende sozinho, a cada aviso, se o microfone ouve os
  avisos: com fone de ouvido ele percebe que não e deixa de segurar a fala.

## Comparação com o Chrome

As mesmas gravações (uma voz sintetizada e uma leitura gravada por arquivo, duas
combinações, com reverberação de sala) passadas pelo `getUserMedia` do Chrome
159 com cancelamento de eco, supressão de ruído e ganho automático ligados, e
por este motor na configuração padrão. O Google Meet pode somar um tratamento
próprio a esse, que não foi medido.

| Microfone | O que se mede | Chrome | 1.2.0 | agora |
|---|---|---|---|---|
| voz normal, sala quieta | volume da fala / nos primeiros 3 s (dBFS) | −21 / −15 | −22 / −25 | −23 / −21 |
| voz baixa (−42 dBFS), sala quieta | idem | −22 / −24 | −27 / −38 | −23 / −21 |
| voz normal com digitação | idem | −22 / −18 | −22 / −28 | −23 / −21 |
| voz baixa com ventilador | idem | −22 / −24 | −28 / −40 | −23 / −21 |
| voz normal com digitação | digitação nas pausas (dBFS) | −35 | silêncio | −71 |

A fala que não chega fica em até 0,1% no Chrome e até 0,7% aqui.

## Ouvir fora do app

Para ouvir o que o motor faz com uma gravação, sem abrir o app (sai o que
seria transmitido com cada tipo de supressão de ruído, e cada voz modificada):

```sh
go run ./cmd/audiodemo minha-voz.wav build/demos
```

## Medir

As avaliações não rodam por padrão; pedem gravações de fala (48 kHz, mono) em
`FURITO_SPEECH`:

```sh
# detector de voz, supressão de ruído e vazamento de digitação, nos dois tipos de supressão
FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run 'EvalSpeechEdges|EvalNoiseSuppression|EvalRealSpeech' -v
# o que cada voz modificada faz com o tom, os formantes, o volume e a aspereza
FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalEffects -v
# teclado sem fala: em quantas execuções o microfone abre
FURITO_EVAL=1 go test ./audio/ -run EvalKeyboard -v
# ruídos gravados de verdade (pasta de WAVs "categoria__nome.wav"): quanto tempo
# o microfone fica aberto só com o ruído e quanto dele sai junto com a fala
FURITO_NOISE=pasta FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalNoiseLeak -v -timeout 60m
# voz de fundo (TV, gente conversando no cômodo): quanto tempo abre o microfone
FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalFarVoice -v
# sensibilidade calibrada: o que custa a quem fala e o que segura da voz de fundo
FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalSensitivity -v
```

No macOS dá para gerar fala de teste com as vozes do sistema:

```sh
say -v Luciana -o fala.aiff "Sim, eu acho que fica perto. [[slnc 700]] Fala comigo quando chegar."
afconvert -f WAVE -d LEI16@48000 -c 1 fala.aiff fala.wav
```

Os números citados nesta página vieram de vozes sintetizadas assim e de um
teclado sintético (`audio.SynthKeyboard`), menos os de `EvalNoiseLeak` e
`EvalFarVoice`, que usaram ruídos do [ESC-50](https://github.com/karolpiczak/ESC-50)
(convertidos para 48 kHz mono, nomeados `categoria__arquivo.wav`) e leituras
do [LibriVox](https://librivox.org) em português; nenhuma dessas gravações vem
com o projeto. O teclado sintético é fácil demais: nunca abriu o microfone no
modo neural, e o de verdade abria. Antes de mexer no detector ou na supressão,
meça com ruído gravado.
