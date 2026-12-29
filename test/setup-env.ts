// โหลด env ของ contract test (ไม่อ่าน .env ของ dev ซึ่งอาจชี้ไปเครื่องจริง) และกันยิงใส่เครื่องอื่น
import { loadContractEnv } from './utils/env';

loadContractEnv();
