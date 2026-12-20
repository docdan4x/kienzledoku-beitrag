#include <mach-o/dyld.h>
#include <limits.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>
int main(int argc,char **argv) {
  char exe[PATH_MAX], entry[PATH_MAX]; uint32_t n=sizeof(exe);
  if (_NSGetExecutablePath(exe,&n)||argc>3||!strrchr(exe,'/')) return 1;
  *strrchr(exe,'/')=0;
  if(snprintf(entry,sizeof entry,"%s/../Resources/start.py",exe)>=sizeof entry)return 1;
  char *paths[]={"/opt/homebrew/opt/python@3.12/bin/python3.12","/Library/Frameworks/Python.framework/Versions/3.12/bin/python3.12","/opt/homebrew/bin/python3.12","/usr/local/opt/python@3.12/bin/python3.12","/opt/local/bin/python3.12","/usr/local/bin/python3.12",NULL};
  for(char **p=paths;*p;p++){
    char *args[]={*p,"-I","-B","-S",entry,argc>1?argv[1]:NULL,argc>2?argv[2]:NULL,NULL};
    execv(*p,args);
  }
  return 1;
}
