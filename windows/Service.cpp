// SCM process. The service runs as a dedicated, unprivileged local user.
// The attached job owns the PowerShell supervisor and its long-running WSL client.
#include <windows.h>
#include <string>
#include <ntsecapi.h>
#include <sddl.h>

static wchar_t name[]=L"KienzleDoku";
static SERVICE_STATUS_HANDLE handle;
static HANDLE stopEvent;
static void status(DWORD state,DWORD code=NO_ERROR,DWORD checkpoint=0) {
    SERVICE_STATUS s{};
    s.dwServiceType=SERVICE_WIN32_OWN_PROCESS; s.dwCurrentState=state;
    s.dwWin32ExitCode=code; s.dwCheckPoint=checkpoint;
    if(checkpoint) s.dwWaitHint=60000;
    if(state==SERVICE_RUNNING) s.dwControlsAccepted=SERVICE_ACCEPT_STOP|SERVICE_ACCEPT_SHUTDOWN;
    SetServiceStatus(handle,&s);
}
static void WINAPI control(DWORD code) {
    if(code==SERVICE_CONTROL_STOP || code==SERVICE_CONTROL_SHUTDOWN) {
        status(SERVICE_STOP_PENDING,NO_ERROR,1);
        SetEvent(stopEvent);
    }
}
static void WINAPI run(DWORD,LPWSTR*) {
    stopEvent=CreateEventW(nullptr,TRUE,FALSE,nullptr);
    handle=RegisterServiceCtrlHandlerW(name,control);
    if(!handle) return;
    status(SERVICE_START_PENDING,NO_ERROR,1);
    wchar_t path[MAX_PATH],system[MAX_PATH];
    GetModuleFileNameW(nullptr,path,MAX_PATH); GetSystemDirectoryW(system,MAX_PATH);
    auto dir=std::wstring(path);dir.resize(dir.find_last_of(L'\\'));
    auto base=dir.substr(0,dir.find_last_of(L'\\'));
    auto exe=std::wstring(system)+L"\\WindowsPowerShell\\v1.0\\powershell.exe";
    auto cmd=L"\""+exe+L"\" -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -File \""+dir+L"\\windows\\Service.ps1\"";
    auto flag=base+L"\\Temp\\stop.request";
    DeleteFileW(flag.c_str());
    HANDLE job=CreateJobObjectW(nullptr,nullptr);
    JOBOBJECT_EXTENDED_LIMIT_INFORMATION limit{};
    limit.BasicLimitInformation.LimitFlags=JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
    PROCESS_INFORMATION pi{};STARTUPINFOW si{};si.cb=sizeof(si);
    if(!job || !stopEvent || !SetInformationJobObject(job,JobObjectExtendedLimitInformation,&limit,sizeof(limit))
       || !CreateProcessW(exe.c_str(),cmd.data(),nullptr,nullptr,FALSE,CREATE_SUSPENDED|CREATE_NO_WINDOW,nullptr,dir.c_str(),&si,&pi)
       || !AssignProcessToJobObject(job,pi.hProcess) || ResumeThread(pi.hThread)==DWORD(-1)) {
        auto error=GetLastError();
        if(pi.hProcess) TerminateProcess(pi.hProcess,1);
        status(SERVICE_STOPPED,error);return;
    }
    CloseHandle(pi.hThread);
    status(SERVICE_RUNNING);
    HANDLE handles[]={stopEvent,pi.hProcess};
    bool stopped=WaitForMultipleObjects(2,handles,FALSE,INFINITE)==WAIT_OBJECT_0;
    if(stopped) {
        auto file=CreateFileW(flag.c_str(),GENERIC_WRITE,0,nullptr,CREATE_ALWAYS,FILE_ATTRIBUTE_NORMAL,nullptr);
        if(file!=INVALID_HANDLE_VALUE) CloseHandle(file);
        for(DWORD n=2;n<26 && WaitForSingleObject(pi.hProcess,2000)==WAIT_TIMEOUT;++n)
            status(SERVICE_STOP_PENDING,NO_ERROR,n);
    }
    CloseHandle(job);CloseHandle(pi.hProcess);CloseHandle(stopEvent);
    status(SERVICE_STOPPED,stopped?NO_ERROR:ERROR_PROCESS_ABORTED);
}
static int grant(PCWSTR sidString) {
    PSID sid=nullptr;
    if(!ConvertStringSidToSidW(sidString,&sid))return 1;
    LSA_OBJECT_ATTRIBUTES obj{};obj.Length=sizeof(obj);
    LSA_HANDLE policy;
    if(LsaOpenPolicy(nullptr,&obj,POLICY_LOOKUP_NAMES|POLICY_CREATE_ACCOUNT,&policy))return 2;
    wchar_t logon[]=L"SeServiceLogonRight";
    LSA_UNICODE_STRING right{sizeof(logon)-sizeof(wchar_t),sizeof(logon),logon};
    auto error=LsaAddAccountRights(policy,sid,&right,1);
    LsaClose(policy);LocalFree(sid);return LsaNtStatusToWinError(error);
}
int wmain(int argc,wchar_t**argv) {
    if(argc==3 && !wcscmp(argv[1],L"--grant-service")) return grant(argv[2]);
    SERVICE_TABLE_ENTRYW table[]={{name,run},{nullptr,nullptr}};
    return StartServiceCtrlDispatcherW(table)?0:1;
}
