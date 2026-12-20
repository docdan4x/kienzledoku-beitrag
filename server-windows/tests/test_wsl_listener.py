"""WSL Commander. Never open a LAN socket or change local systemd services in tests."""
import errno
import http.client
import json
import os
from pathlib import Path
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import control
import serial_server as runtime

IP = '192.0.2.6'


class ListenerTests(unittest.TestCase):
    def test_explicit_address_for_current_boot_only(self):
        cfg = dict(Commander=True, NetworkMode='lan', NetworkAddress=IP, DirectCommanderAddress=IP)
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)/'test.env'
            for address in ['0.0.0.0', '127.0.0.1', '224.0.0.1', '::', IP+'\nBAD=x', '192.0.2.8']:
                with self.subTest(address=address), self.assertRaises(ValueError):
                    control.wsl_listener(cfg, address, path)
                self.assertFalse(path.exists())
            for key, value in [('NetworkMode','local'), ('DirectCommanderAddress',''), ('Commander',False)]:
                with self.assertRaises(ValueError):
                    control.wsl_listener(dict(cfg, **{key:value}), IP, path)
            self.assertTrue(control.wsl_listener(cfg, IP, path))
            self.assertEqual(path.read_text(), 'KIENZLEDOKU_WSL_LAN='+IP+'\n')
            self.assertFalse(control.wsl_listener(cfg, IP, path))
            self.assertTrue(control.wsl_listener(cfg, None, path))
            self.assertFalse(path.exists())
            self.assertFalse(control.wsl_listener(cfg, None, path))

    def test_lan_uses_same_port_and_retries_dhcp_only(self):
        api = SimpleNamespace(server_address=('127.0.0.1',8185), server_port=8185)
        with patch.object(runtime, 'LanSocket') as listener, patch.object(runtime.time, 'sleep') as sleep:
            for address in ['0.0.0.0','::1','127.2.3.4','255.255.255.255','224.0.0.1','host']:
                with self.assertRaises(ValueError):
                    runtime.open_lan(api,address)
            listener.assert_not_called()
            listener.side_effect = [OSError(errno.EADDRNOTAVAIL,'DHCP'), 'ready']
            self.assertEqual(runtime.open_lan(api, IP),'ready')
            listener.assert_called_with((IP,8185),api)
            sleep.assert_called_once_with(1)
            listener.side_effect = OSError(errno.EADDRINUSE,'conflict')
            with self.assertRaises(OSError):
                runtime.open_lan(api, IP)
            self.assertEqual(listener.call_count,3)

    def test_both_http_listeners_share_auth_state_and_shutdown(self):
        settings = SimpleNamespace(token_env='KD_TEST_216',auth_enabled=True,
            prompt_path=str(Path(runtime.__file__).parent/'prompt_documentation.txt'),
            enabled_fields=['anamnese'], remote_llm_url='',remote_diar_url='')
        counter = []
        def status():
            counter.append(1)
            return {'name':'kienzledoku-commander','number':len(counter)}
        with patch.dict(os.environ, KD_TEST_216='synthetic-local-only'):
            api = runtime.API(('127.0.0.1',0),SimpleNamespace(settings=settings,status=status))
        # Substitute a second ephemeral loopback port for the LAN interface on macOS.
        lan = runtime.LanSocket(('127.0.0.1',0),api)
        self.assertIs(lan.process_request.__self__, api)
        def request(port, token):
            conn=http.client.HTTPConnection('127.0.0.1',port,timeout=4)
            try:
                conn.request('GET','/v1/runtime/status',headers={'Authorization':'Bearer '+token})
                resp=conn.getresponse()
                return resp.status,json.loads(resp.read())
            finally:
                conn.close()
        with patch.object(runtime,'open_lan',return_value=lan), patch.object(runtime.signal,'signal'):
            worker=threading.Thread(target=runtime.serve,args=(api,IP),daemon=True)
            worker.start()
            try:
                for i,port in enumerate([api.server_port,lan.server_address[1]],1):
                    self.assertEqual(request(port,'wrong')[0],401)
                    code,data=request(port,'synthetic-local-only')
                    self.assertEqual((code,data['number']),(200,i))
            finally:
                api.shutdown()
                worker.join(4)
            self.assertFalse(worker.is_alive())
            self.assertEqual((api.fileno(),lan.fileno()),(-1,-1))
