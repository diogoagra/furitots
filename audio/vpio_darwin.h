#ifndef FURITO_VPIO_DARWIN_H
#define FURITO_VPIO_DARWIN_H

#include <stdint.h>

// Unidade de processamento de voz do macOS (VoiceProcessingIO): captura e
// saída na mesma unidade, com cancelamento de eco feito pelo sistema.
typedef struct FuritoVP FuritoVP;

// Os dispositivos que valem agora. O identificador (uid) não muda; o número do
// dispositivo muda até quando a própria unidade de voz abre.
typedef struct {
    char input[256];  // uid
    char output[256]; // uid
    int speaker;      // a saída é alto-falante: 1 sim, 0 não (fone), -1 não dá para saber
    int rawMic;       // o microfone embutido está com os canais crus à mostra (ver rawBuiltInMic)
    int shared;       // outro programa está usando um microfone: 1 sim, 0 não, -1 não dá para saber
    char better[256]; // nome do microfone do Mac, se o em uso é o de um fone Bluetooth em qualidade de telefone
} FuritoRoute;

// Resolve os dispositivos pelos nomes escolhidos ("" ou desconectado = o padrão
// do sistema).
void furito_route(const char *input, const char *output, FuritoRoute *route);

// Inicia a unidade em 48 kHz mono de 16 bits, nos dispositivos com os nomes
// dados ("" = o padrão do sistema). Devolve NULL em caso de falha, com o código
// do sistema em *status.
FuritoVP *furito_vp_start(uintptr_t handle, const char *input, const char *output, int *status);
void furito_vp_stop(FuritoVP *vp);

int furito_mic_mode(void);
void furito_show_mic_modes(void);

#endif
