#pragma once
typedef struct OrbiVM OrbiVM;
OrbiVM *orbi_vm_new(void);
char *orbi_eval(OrbiVM *vm, const char *script);
void orbi_vm_destroy(OrbiVM *vm);
